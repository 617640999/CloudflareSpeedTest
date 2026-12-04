// Package api 提供基于 Gin 的 HTTP 服务：配置 CRUD、配置导入导出、测速执行、
// 任务状态、WebSocket 实时进度推送，以及前端静态资源服务。
package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"cfst-web/internal/clashgen"
	"cfst-web/internal/config"
	"cfst-web/internal/runner"
	"cfst-web/internal/scheduler"
)

// Server 封装 HTTP 服务依赖。
type Server struct {
	store      *config.Store
	pingStore  *config.PingResultStore
	speedStore *config.SpeedResultStore
	runner     *runner.Runner
	scheduler  *scheduler.Scheduler

	// hub 用于广播进度信息给所有 WebSocket 客户端
	hub *wsHub

	// snapshot 用于页面刷新后补发当前进度、最近日志和最近结果
	snapshotMu           sync.RWMutex
	lastProgress         *runner.Progress
	lastProgressConfigID string
	lastResult           *runner.Result
	logHistory           []wsLogEntry
}

// wsLogEntry 一条可回放的运行日志。
type wsLogEntry struct {
	configID string
	line     string
}

const maxReplayLogs = 2000

// wsHub 维护所有 WebSocket 连接并广播消息。
type wsHub struct {
	mu      sync.RWMutex
	writeMu sync.Mutex // gorilla/websocket 连接不支持并发写，所有写操作必须串行化
	clients map[*websocket.Conn]bool
}

func newWSHub() *wsHub {
	return &wsHub{clients: make(map[*websocket.Conn]bool)}
}

// write 以互斥方式向单个连接写一条消息，避免并发写导致 panic。
func (h *wsHub) write(conn *websocket.Conn, messageType int, data []byte) {
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_ = conn.WriteMessage(messageType, data)
}

// broadcast 向所有客户端广播一条 JSON 消息。
func (h *wsHub) broadcast(v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for conn := range h.clients {
		h.write(conn, websocket.TextMessage, data)
	}
}

func wsMessageBytes(v interface{}) []byte {
	data, _ := json.Marshal(v)
	return data
}

// rememberProgress 记录最新进度，供新连接的客户端回放。
func (s *Server) rememberProgress(configID string, p runner.Progress) {
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	cp := p
	s.lastProgress = &cp
	s.lastProgressConfigID = configID
}

// rememberResult 记录最近一次结果，供新连接的客户端回放。
func (s *Server) rememberResult(result *runner.Result) {
	if result == nil {
		return
	}
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	cp := *result
	s.lastResult = &cp
}

// rememberLog 记录最近的运行日志，超出上限时丢弃最早的部分。
func (s *Server) rememberLog(configID, line string) {
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	s.logHistory = append(s.logHistory, wsLogEntry{configID: configID, line: line})
	if len(s.logHistory) > maxReplayLogs {
		s.logHistory = append([]wsLogEntry(nil), s.logHistory[len(s.logHistory)-maxReplayLogs:]...)
	}
}

// clearReplayState 在提交新任务时清空上一次任务的进度与日志快照。
func (s *Server) clearReplayState() {
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	s.lastProgress = nil
	s.lastProgressConfigID = ""
	s.logHistory = nil
}

// NewServer 创建 HTTP 服务实例。
func NewServer(store *config.Store, pingStore *config.PingResultStore, speedStore *config.SpeedResultStore, r *runner.Runner, sch *scheduler.Scheduler) *Server {
	s := &Server{
		store:      store,
		pingStore:  pingStore,
		speedStore: speedStore,
		runner:     r,
		scheduler:  sch,
		hub:        newWSHub(),
	}
	// 将 runner 的进度与任务完成事件接入 hub
	r.SetOnJobDone(func(result *runner.Result) {
		s.rememberResult(result)
		s.hub.broadcast(map[string]interface{}{
			"type":   "job_done",
			"result": result,
		})
	})
	// 将 cfst-core 的命令行输出实时广播到前端，并保留最近若干行用于刷新回放
	r.SetOnLog(func(configID, line string) {
		s.rememberLog(configID, line)
		s.hub.broadcast(map[string]interface{}{
			"type":     "log",
			"configId": configID,
			"line":     line,
		})
	})
	return s
}

// SetupRouter 注册所有路由。
func (s *Server) SetupRouter(staticFS http.FileSystem) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())

	api := router.Group("/api")
	{
		// 配置管理
		api.GET("/configs", s.listConfigs)
		api.POST("/configs", s.createConfig)
		api.GET("/configs/:id", s.getConfig)
		api.PUT("/configs/:id", s.updateConfig)
		api.DELETE("/configs/:id", s.deleteConfig)

		// 数据库一键导出/导入（迁移）
		api.GET("/export", s.exportDB)
		api.GET("/export/csv/:type", s.exportCSV)
		api.GET("/clash/download/:filename", s.downloadClash)
		api.POST("/import", s.importDB)

		// 测速执行
		api.POST("/run", s.runSpeedTest)
		api.GET("/status", s.getStatus)

		// 延迟测速结果（供「真实测速」复用）
		api.GET("/ping-results", s.listPingResults)
		api.DELETE("/ping-results/:id", s.deletePingResult)

		// 测速结果（替代 CSV 文件）
		api.GET("/speed-results", s.listSpeedResults)
		api.DELETE("/speed-results/:id", s.deleteSpeedResult)
		api.POST("/speed-results/:id/clash", s.generateClashFromSpeedResult)

		// 定时任务
		api.POST("/scheduler/reload", s.reloadScheduler)

		// WebSocket 实时进度
		api.GET("/ws", s.wsHandler)
	}

	// 兼容前端直接连接 /ws（前端 connectWS 使用该路径）
	router.GET("/ws", s.wsHandler)

	// 健康检查
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// 前端静态资源
	if staticFS != nil {
		fileServer := http.FileServer(staticFS)
		router.NoRoute(func(c *gin.Context) {
			// 尝试直接服务静态文件
			if c.Request.Method == http.MethodGet {
				if f, err := staticFS.Open(c.Request.URL.Path); err == nil {
					_ = f.Close()
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
				// SPA 路由回退到 index.html
				if f, err := staticFS.Open("/index.html"); err == nil {
					_ = f.Close()
					c.Request.URL.Path = "/"
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
			}
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		})
	}

	return router
}

// ---- 配置 CRUD ----

func (s *Server) listConfigs(c *gin.Context) {
	list, err := s.store.Load()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func (s *Server) getConfig(c *gin.Context) {
	cfg, err := s.store.Get(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) createConfig(c *gin.Context) {
	// 以默认配置为基础，覆盖用户提供的字段（避免未传字段被置零）
	cfg := *config.Default()
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误: " + err.Error()})
		return
	}
	// 新配置强制清空 ID，由 store 生成
	cfg.ID = ""
	if err := s.store.Upsert(&cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) updateConfig(c *gin.Context) {
	id := c.Param("id")
	var cfg config.Config
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误: " + err.Error()})
		return
	}
	cfg.ID = id
	if err := s.store.Upsert(&cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) deleteConfig(c *gin.Context) {
	if err := s.store.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// ---- 数据库导出/导入（一键迁移） ----

// exportDB 将当前 SQLite 数据库打包为一个 .db 文件下载。
// 通过 VACUUM INTO 生成一致的备份文件，保证迁移时数据完整。
func (s *Server) exportDB(c *gin.Context) {
	tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("cfst-backup-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmpPath)

	stmt := fmt.Sprintf("VACUUM INTO '%s'", strings.ReplaceAll(tmpPath, "'", "''"))
	if _, err := s.store.DB().Exec(stmt); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "导出数据库失败: " + err.Error()})
		return
	}
	c.FileAttachment(tmpPath, "cfst-backup.db")
}

// exportCSV 将配置、延迟结果或最终测速结果导出为 UTF-8 BOM CSV，便于 Excel 直接打开。
func (s *Server) exportCSV(c *gin.Context) {
	var filename string
	var header []string
	rows := make([][]string, 0)

	switch c.Param("type") {
	case "configs":
		list, err := s.store.Load()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		filename = "cfst-configs.csv"
		header = []string{
			"ID", "名称", "描述", "创建时间", "更新时间",
			"并发线程", "每段随机IP数", "测速次数", "下载测速数量", "下载测速时间(秒)", "TCP端口", "测速地址",
			"HTTPing", "有效状态码", "地区码", "延迟上限(ms)", "延迟下限(ms)", "丢包率上限", "速度下限(MB/s)",
			"显示数量", "Clash节点数量", "IP段文件", "IP段文本", "测速全部IP", "禁用下载测速", "调试模式", "Cron表达式", "定时任务启用",
		}
		for _, cfg := range list {
			rows = append(rows, []string{
				cfg.ID, cfg.Name, cfg.Description, formatCSVTime(cfg.CreatedAt), formatCSVTime(cfg.UpdatedAt),
				strconv.Itoa(cfg.Routines), strconv.Itoa(cfg.RandomIPNum), strconv.Itoa(cfg.PingTimes),
				strconv.Itoa(cfg.TestCount), strconv.Itoa(cfg.DownloadTime), strconv.Itoa(cfg.TCPPort), cfg.URL,
				boolText(cfg.Httping), strconv.Itoa(cfg.HttpingStatusCode), cfg.HttpingCFColo,
				strconv.Itoa(cfg.MaxDelay), strconv.Itoa(cfg.MinDelay), formatFloat(cfg.MaxLossRate*100, 2) + "%",
				formatFloat(cfg.MinSpeed, 2), strconv.Itoa(cfg.PrintNum), strconv.Itoa(cfg.ClashTopN), cfg.IPFile, cfg.IPText,
				boolText(cfg.TestAll), boolText(cfg.Disable), boolText(cfg.Debug), cfg.CronExpr, boolText(cfg.CronEnabled),
			})
		}
	case "ping":
		list, err := s.pingStore.Load()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		filename = "cfst-ping-results.csv"
		header = []string{"结果ID", "结果名称", "配置名称", "创建时间", "IP", "平均延迟(ms)", "丢包率", "发送", "接收", "地区"}
		for _, pr := range list {
			for _, item := range pr.Items {
				rows = append(rows, []string{
					pr.ID, pr.Name, pr.ConfigName, formatCSVTime(pr.CreatedAt), item.IP,
					formatFloat(item.DelayMs, 2), formatFloat(item.LossRate*100, 2) + "%",
					strconv.Itoa(item.Sended), strconv.Itoa(item.Received), item.Colo,
				})
			}
		}
	case "speed":
		list, err := s.speedStore.Load()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		filename = "cfst-speed-results.csv"
		header = []string{"结果ID", "配置名称", "模式", "开始时间", "结束时间", "耗时", "IP", "平均延迟(ms)", "丢包率", "发送", "接收", "下载速度(MB/s)", "地区"}
		for _, sr := range list {
			for _, item := range sr.Items {
				rows = append(rows, []string{
					sr.ID, sr.ConfigName, sr.Mode, formatCSVTime(sr.StartTime), formatCSVTime(sr.EndTime), sr.Duration,
					item.IP, formatFloat(item.DelayMs, 2), formatFloat(item.LossRate*100, 2) + "%",
					strconv.Itoa(item.Sended), strconv.Itoa(item.Received), formatFloat(item.DownloadSpeed, 2), item.Colo,
				})
			}
		}
	default:
		c.JSON(http.StatusNotFound, gin.H{"error": "未知的 CSV 导出类型"})
		return
	}

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Status(http.StatusOK)
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel 中文兼容
	w := csv.NewWriter(c.Writer)
	_ = w.Write(header)
	for _, row := range rows {
		_ = w.Write(row)
	}
	w.Flush()
}

var generatedClashName = regexp.MustCompile(`^\d{14}(-\d+)?\.yaml$`)

// downloadClash 下载自动生成的 Clash 配置，只允许时间戳命名的 YAML。
func (s *Server) downloadClash(c *gin.Context) {
	name := c.Param("filename")
	if filepath.Base(name) != name || !generatedClashName.MatchString(name) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "非法的文件名"})
		return
	}
	if _, err := os.Stat(name); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "文件不存在"})
		return
	}
	c.FileAttachment(name, name)
}

func formatCSVTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

func formatFloat(v float64, precision int) string {
	return strconv.FormatFloat(v, 'f', precision, 64)
}

func boolText(v bool) string {
	if v {
		return "是"
	}
	return "否"
}

// importDB 上传一个 .db 备份文件，将其中的数据导入当前数据库。
// 默认合并导入；若请求携带 ?replace=1 则先清空对应表再导入。
func (s *Server) importDB(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请上传数据库文件（file 字段）"})
		return
	}
	tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("cfst-import-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmpPath)
	if err := c.SaveUploadedFile(file, tmpPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存上传文件失败: " + err.Error()})
		return
	}

	replace := c.Query("replace") == "1"
	if err := s.importDBFromFile(tmpPath, replace); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"message": "已导入"})
}

// importDBFromFile 通过 ATTACH 把另一个 SQLite 文件中的数据合并进当前数据库。
func (s *Server) importDBFromFile(path string, replace bool) error {
	db := s.store.DB()

	attach := fmt.Sprintf("ATTACH DATABASE '%s' AS src", strings.ReplaceAll(path, "'", "''"))
	if _, err := db.Exec(attach); err != nil {
		return fmt.Errorf("无法读取数据库文件: %w", err)
	}
	defer func() { _, _ = db.Exec("DETACH DATABASE src") }()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	tables := []string{"configs", "ping_results", "speed_results"}
	for _, t := range tables {
		// 仅当源文件包含该表时才导入，避免结构不一致报错
		var exists int
		if err := tx.QueryRow(
			"SELECT COUNT(*) FROM src.sqlite_master WHERE type='table' AND name=?", t,
		).Scan(&exists); err != nil || exists == 0 {
			continue
		}
		if replace {
			if _, err := tx.Exec("DELETE FROM " + t); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(
			"INSERT OR REPLACE INTO " + t + " (id, data, created_at) SELECT id, data, created_at FROM src." + t,
		); err != nil {
			return fmt.Errorf("导入 %s 失败: %w", t, err)
		}
	}
	return tx.Commit()
}

// ---- 测速执行 ----

// runSpeedTest 提交测速任务。请求体字段：
//   - configId：配置 ID（可选，缺省用默认配置）
//   - mode：测速模式 full（一键）/ ping（单测延迟）/ speed（真实测速）/ retest（优选复测），缺省 full
//   - pingResultId：speed/retest 模式使用的延迟结果 ID，缺省用最新一条
//   - limit：retest 模式按「丢包率低 → 延迟低」取前 N 项，缺省 100
func (s *Server) runSpeedTest(c *gin.Context) {
	var req struct {
		ConfigID     string `json:"configId"`
		Mode         string `json:"mode"`
		PingResultID string `json:"pingResultId"`
		Limit        int    `json:"limit"`
	}
	_ = c.ShouldBindJSON(&req)

	mode := runner.RunMode(req.Mode)
	switch mode {
	case runner.ModePing, runner.ModeSpeed, runner.ModeRetest:
	default:
		mode = runner.ModeFull
	}

	var cfg *config.Config
	if req.ConfigID != "" {
		var err error
		cfg, err = s.store.Get(req.ConfigID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
	} else {
		cfg = config.Default()
	}

	// 提交任务前清空上一次的进度/日志快照（进度和日志通过 WebSocket 广播）
	s.clearReplayState()
	progressCB := func(p runner.Progress) {
		s.rememberProgress(cfg.ID, p)
		s.hub.broadcast(map[string]interface{}{
			"type":     "progress",
			"configId": cfg.ID,
			"progress": p,
		})
	}
	var done <-chan *runner.Result
	if mode == runner.ModeRetest {
		limit := req.Limit
		if limit <= 0 {
			limit = 100
		}
		done = s.runner.RunRetest(context.Background(), cfg, req.PingResultID, limit, progressCB)
	} else {
		done = s.runner.RunStage(context.Background(), cfg, mode, req.PingResultID, progressCB)
	}

	// 立即返回受理成功，结果异步返回
	c.JSON(http.StatusAccepted, gin.H{
		"message":  "测速任务已提交",
		"configId": cfg.ID,
		"queued":   s.runner.QueueLen() > 0,
	})

	// 后台等待结果并通过 WebSocket 广播（避免阻塞请求）
	go func() {
		result := <-done
		s.rememberResult(result)
		s.hub.broadcast(map[string]interface{}{
			"type":     "result",
			"configId": cfg.ID,
			"result":   result,
		})
	}()
}

func (s *Server) getStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"running":  s.runner.IsRunning(),
		"queueLen": s.runner.QueueLen(),
	})
}

// ---- 延迟测速结果 ----

// listPingResults 返回保存的延迟测速结果列表（按时间倒序，最新的在前）。
func (s *Server) listPingResults(c *gin.Context) {
	list, err := s.pingStore.Load()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// 倒序，最新在前
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

// deletePingResult 删除一条延迟测速结果。
func (s *Server) deletePingResult(c *gin.Context) {
	if err := s.pingStore.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// ---- 测速结果（替代 CSV 文件） ----

// listSpeedResults 返回保存的测速结果列表（按时间倒序，最新的在前）。
func (s *Server) listSpeedResults(c *gin.Context) {
	list, err := s.speedStore.Load()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// 倒序，最新在前
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

// deleteSpeedResult 删除一条测速结果。
// generateClashFromSpeedResult 按某条历史测速结果重新生成 Clash YAML。
func (s *Server) generateClashFromSpeedResult(c *gin.Context) {
	sr, err := s.speedStore.Get(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}

	topN := clashgen.DefaultTopN
	if cfg, err := s.store.Get(sr.ConfigID); err == nil && cfg.ClashTopN > 0 {
		topN = cfg.ClashTopN
	}

	items := append([]config.SpeedResultItem(nil), sr.Items...)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].DownloadSpeed > items[j].DownloadSpeed
	})
	ips := make([]string, 0, topN)
	seen := make(map[string]bool, topN)
	for _, item := range items {
		if item.DownloadSpeed <= 0 || item.IP == "" || seen[item.IP] {
			continue
		}
		seen[item.IP] = true
		ips = append(ips, item.IP)
		if len(ips) >= topN {
			break
		}
	}
	if len(ips) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该测速结果中没有带下载速度的可用 IP，无法生成 Clash 配置"})
		return
	}

	generated, err := clashgen.Generate(clashgen.DefaultTemplate, topN, ips)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	resp := gin.H{
		"clashFile":  filepath.Base(generated.Path),
		"clashCount": generated.Count,
	}
	if generated.Count < topN {
		resp["warning"] = fmt.Sprintf("该结果只有 %d 个可用节点，已按实际数量生成（配置要求 %d 个）", generated.Count, topN)
	}
	c.JSON(http.StatusOK, resp)
}

func (s *Server) deleteSpeedResult(c *gin.Context) {
	if err := s.speedStore.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

func (s *Server) reloadScheduler(c *gin.Context) {
	if err := s.scheduler.Reload(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "定时任务已重新加载"})
}

// ---- WebSocket ----

var upgrader = websocket.Upgrader{
	CheckOrigin:     func(r *http.Request) bool { return true }, // 允许跨域（内网服务）
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

// replayTo 向新连接的客户端补发当前任务现场：状态、最新进度、最近日志、最近结果。
func (s *Server) replayTo(conn *websocket.Conn) {
	running := s.runner.IsRunning()
	s.hub.write(conn, websocket.TextMessage, wsMessageBytes(map[string]interface{}{
		"type":     "status",
		"running":  running,
		"queueLen": s.runner.QueueLen(),
		"configId": s.runner.CurrentConfigID(),
	}))

	s.snapshotMu.RLock()
	progress := s.lastProgress
	progressConfigID := s.lastProgressConfigID
	logs := append([]wsLogEntry(nil), s.logHistory...)
	result := s.lastResult
	s.snapshotMu.RUnlock()

	if progress != nil {
		p := *progress
		s.hub.write(conn, websocket.TextMessage, wsMessageBytes(map[string]interface{}{
			"type":     "progress",
			"configId": progressConfigID,
			"progress": p,
			"replay":   true,
		}))
	}
	for _, l := range logs {
		s.hub.write(conn, websocket.TextMessage, wsMessageBytes(map[string]interface{}{
			"type":     "log",
			"configId": l.configID,
			"line":     l.line,
			"replay":   true,
		}))
	}
	if result != nil && !running {
		s.hub.write(conn, websocket.TextMessage, wsMessageBytes(map[string]interface{}{
			"type":     "result",
			"configId": result.ConfigID,
			"result":   result,
			"replay":   true,
		}))
	}
}

func (s *Server) wsHandler(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	s.hub.mu.Lock()
	s.hub.clients[conn] = true
	s.hub.mu.Unlock()

	// 连接建立后回放当前状态、进度、日志和最近结果，使刷新页面后仍能看到现场
	s.replayTo(conn)

	// 读循环：用于检测客户端断开，并支持 ping/pong 保活
	go func() {
		defer func() {
			s.hub.mu.Lock()
			delete(s.hub.clients, conn)
			s.hub.mu.Unlock()
			_ = conn.Close()
		}()
		conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			return nil
		})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	// 心跳
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			s.hub.mu.RLock()
			_, ok := s.hub.clients[conn]
			s.hub.mu.RUnlock()
			if !ok {
				return
			}
			s.hub.writeMu.Lock()
			err := conn.WriteMessage(websocket.PingMessage, nil)
			s.hub.writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}()
}
