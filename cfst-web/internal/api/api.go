// Package api 提供基于 Gin 的 HTTP 服务：配置 CRUD、配置导入导出、测速执行、
// 任务状态、WebSocket 实时进度推送，以及前端静态资源服务。
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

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
}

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
		s.hub.broadcast(map[string]interface{}{
			"type":   "job_done",
			"result": result,
		})
	})
	// 将 cfst-core 的命令行输出实时广播到前端
	r.SetOnLog(func(configID, line string) {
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
//   - mode：测速模式 full（一键）/ ping（单测延迟）/ speed（真实测速），缺省 full
//   - pingResultId：speed 模式使用的延迟结果 ID，缺省用最新一条
func (s *Server) runSpeedTest(c *gin.Context) {
	var req struct {
		ConfigID     string `json:"configId"`
		Mode         string `json:"mode"`
		PingResultID string `json:"pingResultId"`
	}
	_ = c.ShouldBindJSON(&req)

	mode := runner.RunMode(req.Mode)
	if mode != runner.ModePing && mode != runner.ModeSpeed {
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

	// 提交任务（进度通过 WebSocket 广播）
	done := s.runner.RunStage(context.Background(), cfg, mode, req.PingResultID, func(p runner.Progress) {
		s.hub.broadcast(map[string]interface{}{
			"type":     "progress",
			"configId": cfg.ID,
			"progress": p,
		})
	})

	// 立即返回受理成功，结果异步返回
	c.JSON(http.StatusAccepted, gin.H{
		"message":  "测速任务已提交",
		"configId": cfg.ID,
		"queued":   s.runner.QueueLen() > 0,
	})

	// 后台等待结果并通过 WebSocket 广播（避免阻塞请求）
	go func() {
		result := <-done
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

func (s *Server) wsHandler(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	s.hub.mu.Lock()
	s.hub.clients[conn] = true
	s.hub.mu.Unlock()

	// 连接建立后，立即推送当前状态
	s.hub.writeMu.Lock()
	_ = conn.WriteJSON(map[string]interface{}{
		"type":    "status",
		"running": s.runner.IsRunning(),
		"queueLen": s.runner.QueueLen(),
	})
	s.hub.writeMu.Unlock()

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
