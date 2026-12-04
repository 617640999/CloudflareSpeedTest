// Package runner 封装测速核心逻辑，把 cfst-core 的 task 包全局变量参数化，
// 通过串行队列保证同一时刻只有一个测速任务在执行，从而避免并发修改全局状态。
//
// 重要：本包只负责「设置参数 -> 调用 task 核心 -> 收集结果」，不改动 task 包内部算法。
package runner

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fatih/color"

	"cfst-core/task"
	"cfst-core/utils"

	"cfst-web/internal/clashgen"

	"cfst-web/internal/config"
)

// ResultItem 单条测速结果。
type ResultItem struct {
	IP            string  `json:"ip"`
	Sended        int     `json:"sended"`
	Received      int     `json:"received"`
	LossRate      float64 `json:"lossRate"`
	DelayMs       float64 `json:"delayMs"`       // 平均延迟（毫秒）
	DownloadSpeed float64 `json:"downloadSpeed"` // 下载速度（MB/s）
	Colo          string  `json:"colo"`          // 地区码
}

// Result 一次测速的结果。
type Result struct {
	ConfigID   string       `json:"configId"`
	ConfigName string       `json:"configName"`
	Mode       string       `json:"mode"` // 测速模式：full / ping / speed
	StartTime  time.Time    `json:"startTime"`
	EndTime    time.Time    `json:"endTime"`
	Duration   string       `json:"duration"`
	Items      []ResultItem `json:"items"`
	Output     string       `json:"output"`    // 结果 CSV 文件路径
	ClashFile  string       `json:"clashFile"` // 自动生成的 Clash YAML 文件名
	ClashCount int          `json:"clashCount"`
	Warning    string       `json:"warning"` // 非致命警告（如结果不足 N 个）
	Error      string       `json:"error"`   // 错误信息（如有）
}

// RunMode 测速模式。
type RunMode string

const (
	ModeFull   RunMode = "full"   // 一键测速：延迟 + 下载
	ModePing   RunMode = "ping"   // 单测延迟
	ModeSpeed  RunMode = "speed"  // 真实测速：对延迟结果做下载测速
	ModeRetest RunMode = "retest" // 优选复测：从延迟结果取前 N 个 IP，重新测延迟 + 下载
)

// Progress 测速过程中的进度信息，用于实时反馈。
type Progress struct {
	Stage   string  `json:"stage"`   // 阶段：idle / pinging / downloading / done / error
	Message string  `json:"message"` // 描述信息
	Percent float64 `json:"percent"` // 进度百分比 0~100（粗略估算）
	Current int     `json:"current"` // 当前已测地址数（从进度条解析，0 表示未知）
	Total   int     `json:"total"`   // 本次总地址数（从进度条解析，0 表示未知）
}

// ProgressFunc 进度回调。
type ProgressFunc func(p Progress)

// LogFunc 日志输出回调，用于把 cfst-core 的命令行输出实时推送到前端。
type LogFunc func(configID string, line string)

// Runner 测速执行器，内部维护一个串行队列。
type Runner struct {
	mu         sync.Mutex
	running    bool
	queue      []*queuedJob
	onJobDone  func(*Result)
	onLog      LogFunc
	pingStore  *config.PingResultStore
	speedStore *config.SpeedResultStore

	progressMu    sync.Mutex
	progressStage string // 当前阶段，供实时进度回调复用

	hookMu       sync.Mutex
	lastHookEmit time.Time

	currentConfigID string // 当前正在执行的任务配置 ID，供页面刷新后恢复状态
}

type queuedJob struct {
	cfg          *config.Config
	mode         RunMode
	pingResultID string
	limit        int // retest 模式取前 N 个 IP
	progress     ProgressFunc
	done         chan *Result
}

// NewRunner 创建执行器。
func NewRunner(pingStore *config.PingResultStore, speedStore *config.SpeedResultStore) *Runner {
	return &Runner{queue: make([]*queuedJob, 0), pingStore: pingStore, speedStore: speedStore}
}

// SetOnJobDone 设置任务完成回调（供 scheduler 或 API 记录历史）。
func (r *Runner) SetOnJobDone(fn func(*Result)) {
	r.mu.Lock()
	r.onJobDone = fn
	r.mu.Unlock()
}

// SetOnLog 设置日志输出回调（供 API 层把 cfst-core 的命令行输出广播到前端）。
func (r *Runner) SetOnLog(fn LogFunc) {
	r.mu.Lock()
	r.onLog = fn
	r.mu.Unlock()
}

// IsRunning 返回当前是否有任务在执行。
func (r *Runner) IsRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// QueueLen 返回排队中的任务数。
func (r *Runner) QueueLen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.queue)
}

// CurrentConfigID 返回当前正在执行的任务配置 ID，空闲时返回空字符串。
func (r *Runner) CurrentConfigID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.currentConfigID
}

// Run 提交一个完整测速任务（延迟 + 下载），若当前有任务在执行则排队。
// progress 为可选的进度回调（可为 nil）。返回结果 channel，测速完成后会向其中写入结果。
func (r *Runner) Run(ctx context.Context, cfg *config.Config, progress ProgressFunc) <-chan *Result {
	return r.RunStage(ctx, cfg, ModeFull, "", progress)
}

// RunStage 提交指定模式的测速任务。
//   - ModeFull：一键测速（延迟 + 下载）
//   - ModePing：单测延迟
//   - ModeSpeed：真实测速（对 pingResultID 指定的延迟结果做下载测速；为空则用最新一条）
func (r *Runner) RunStage(ctx context.Context, cfg *config.Config, mode RunMode, pingResultID string, progress ProgressFunc) <-chan *Result {
	return r.submit(ctx, &queuedJob{cfg: cfg, mode: mode, pingResultID: pingResultID, progress: progress, done: make(chan *Result, 1)})
}

// RunRetest 从指定延迟结果中按「丢包率低 → 延迟低」取前 limit 个 IP，
// 用当前配置重新测延迟，再对结果做下载测速。pingResultID 为空时用最新一条。
func (r *Runner) RunRetest(ctx context.Context, cfg *config.Config, pingResultID string, limit int, progress ProgressFunc) <-chan *Result {
	return r.submit(ctx, &queuedJob{cfg: cfg, mode: ModeRetest, pingResultID: pingResultID, limit: limit, progress: progress, done: make(chan *Result, 1)})
}

// submit 把任务放入串行队列并在需要时启动工作循环。
func (r *Runner) submit(ctx context.Context, job *queuedJob) <-chan *Result {
	r.mu.Lock()
	r.queue = append(r.queue, job)
	if !r.running {
		r.running = true
		go r.workLoop(ctx)
	}
	r.mu.Unlock()
	return job.done
}

// workLoop 串行处理队列中的任务。
func (r *Runner) workLoop(ctx context.Context) {
	for {
		r.mu.Lock()
		if len(r.queue) == 0 {
			r.running = false
			r.currentConfigID = ""
			r.mu.Unlock()
			return
		}
		job := r.queue[0]
		r.queue = r.queue[1:]
		r.currentConfigID = job.cfg.ID
		r.mu.Unlock()

		result := r.execute(ctx, job.cfg, job.mode, job.pingResultID, job.limit, job.progress)
		job.done <- result

		r.mu.Lock()
		if r.onJobDone != nil {
			r.mu.Unlock()
			r.onJobDone(result)
			r.mu.Lock()
		}
		r.mu.Unlock()
	}
}

// execute 执行单次测速，捕获 panic 以防全局状态问题导致服务崩溃。
func (r *Runner) execute(ctx context.Context, cfg *config.Config, mode RunMode, pingResultID string, limit int, progress ProgressFunc) (result *Result) {
	result = &Result{
		ConfigID:   cfg.ID,
		ConfigName: cfg.Name,
		Mode:       string(mode),
		StartTime:  time.Now(),
	}
	defer func() {
		result.EndTime = time.Now()
		result.Duration = result.EndTime.Sub(result.StartTime).Round(time.Millisecond).String()
		if rec := recover(); rec != nil {
			result.Error = fmt.Sprintf("测速异常: %v", rec)
		}
	}()

	// 0. 预校验（speed/retest 的 IP 来自保存结果或筛选结果，不校验 IP 文件）
	var checkErr error
	if mode == ModeSpeed || mode == ModeRetest {
		checkErr = precheckParams(cfg)
	} else {
		checkErr = precheck(cfg)
	}
	if checkErr != nil {
		result.Error = checkErr.Error()
		log.Printf("[runner] 测速预校验失败: %v", checkErr)
		r.sendProgress(progress, Progress{Stage: "error", Message: result.Error, Percent: 0})
		return result
	}

	// 1. 将配置写入 task / utils 全局变量
	applyConfig(cfg)

	// 1.1 捕获 cfst-core 的命令行输出（stdout/stderr/颜色输出），实时推送到前端
	restoreOutput := r.redirectOutput(cfg.ID)
	defer restoreOutput()

	// 1.2 注册进度回调：非 TTY 下进度条文本不会实时刷新，直接取内部计数更可靠
	utils.SetProgressHook(func(current, total int64) {
		r.emitProgressFromHook(progress, current, total)
	})
	defer utils.SetProgressHook(nil)

	// 2. 获取延迟测速数据：ping/full/retest 模式现测，speed 模式从保存结果读取
	var pingData utils.PingDelaySet
	if mode == ModeSpeed {
		loaded, err := r.loadPingData(pingResultID)
		if err != nil {
			result.Error = err.Error()
			r.sendProgress(progress, Progress{Stage: "error", Message: result.Error, Percent: 0})
			return result
		}
		pingData = loaded
		r.sendProgress(progress, Progress{Stage: "downloading", Message: fmt.Sprintf("已加载延迟结果 %d 个 IP，开始下载测速", len(pingData)), Percent: 5})
	} else {
		r.sendProgress(progress, Progress{Stage: "pinging", Message: "开始延迟测速", Percent: 0})

		if mode == ModeRetest {
			// 优选复测：只测从指定延迟结果中筛出的前 N 个 IP，不再叠加历史全量 IP。
			ipText, err := r.loadRetestIPText(pingResultID, limit)
			if err != nil {
				result.Error = err.Error()
				r.sendProgress(progress, Progress{Stage: "error", Message: result.Error, Percent: 0})
				return result
			}
			task.IPText = ipText
			r.sendProgress(progress, Progress{Stage: "pinging", Message: fmt.Sprintf("已选取前 %d 个 IP，开始优选复测", strings.Count(ipText, ",")+1), Percent: 0})
		} else {
			// 2.1 叠加历史优选 IP（保持 ip.txt 随机测速逻辑，同时让历史优选节点持续参与测试）
			cleanupPingInput := r.preparePingInput(cfg)
			defer cleanupPingInput()
		}

		// 3. 延迟测速
		task.InitRandSeed()
		pingData = task.NewPing().Run()
		// 先丢弃丢包率超阈值的 IP，再丢弃延迟超范围的 IP，最后按延迟升序排序
		pingData = filterAndSortPing(pingData)

		r.sendProgress(progress, Progress{Stage: "pinging", Message: fmt.Sprintf("延迟测速完成，可用 IP %d 个", len(pingData)), Percent: 50})

		// 3.1 若过滤后没有任何可用 IP，给出明确提示而非静默跳过
		if len(pingData) == 0 {
			result.Error = "延迟测速后没有找到满足条件的 IP。请检查过滤条件是否过严（如匹配地区、延迟上限、丢包率上限），或测速地址是否可用。"
			log.Printf("[runner] 测速完成但无满足条件的 IP，配置: %+v", cfg)
			r.sendProgress(progress, Progress{Stage: "error", Message: result.Error, Percent: 50})
			return result
		}

		// 3.2 保存延迟结果，供后续「真实测速」使用
		if err := r.savePingResult(cfg, pingData); err != nil {
			log.Printf("[runner] 保存延迟结果失败: %v", err)
		}

		// 3.3 单测延迟：只返回延迟结果，不做下载测速
		if mode == ModePing {
			result.Items = collectPingItems(pingData)
			r.sendProgress(progress, Progress{Stage: "done", Message: fmt.Sprintf("延迟测速完成，共 %d 个 IP", len(pingData)), Percent: 100})
			return result
		}
	}

	// 4. 下载测速（full / speed / retest 模式）
	r.sendProgress(progress, Progress{Stage: "downloading", Message: "开始下载测速", Percent: 55})
	speedData := task.TestDownloadSpeed(pingData)

	r.sendProgress(progress, Progress{Stage: "downloading", Message: fmt.Sprintf("下载测速完成，结果 %d 条", len(speedData)), Percent: 90})

	// 5. 收集结果
	result.Items = collectItems([]utils.CloudflareIPData(speedData))

	// 5.1 按最终结果顺序生成 Clash 配置（仅成功且有下载速度的节点）
	r.generateClashConfig(cfg, result)

	// 6. 保存测速结果到 SQLite（替代 CSV 文件输出）
	if err := r.saveSpeedResult(result); err != nil {
		log.Printf("[runner] 保存测速结果失败: %v", err)
	}

	r.sendProgress(progress, Progress{Stage: "done", Message: "测速完成", Percent: 100})
	return result
}

// generateClashConfig 按最终结果顺序取前 ClashTopN 个有效 IP，生成带时间戳的 YAML。
func (r *Runner) generateClashConfig(cfg *config.Config, result *Result) {
	ips := make([]string, 0, cfg.ClashTopN)
	seen := make(map[string]bool, cfg.ClashTopN)
	for _, item := range result.Items {
		if item.DownloadSpeed <= 0 || item.IP == "" || seen[item.IP] {
			continue
		}
		seen[item.IP] = true
		ips = append(ips, item.IP)
		if len(ips) >= cfg.ClashTopN {
			break
		}
	}
	if len(ips) == 0 {
		result.Warning = "没有可用的测速结果，未生成 Clash 配置"
		log.Printf("[runner] 未生成 Clash 配置: %s", result.Warning)
		return
	}

	generated, err := clashgen.Generate(clashgen.DefaultTemplate, cfg.ClashTopN, ips)
	if err != nil {
		result.Warning = "生成 Clash 配置失败: " + err.Error()
		log.Printf("[runner] %s", result.Warning)
		return
	}
	result.ClashFile = filepath.Base(generated.Path)
	result.ClashCount = generated.Count
	if generated.Count < cfg.ClashTopN {
		result.Warning = fmt.Sprintf("测速结果只有 %d 个，已按实际数量生成（配置要求 %d 个）", generated.Count, cfg.ClashTopN)
	}
	log.Printf("[runner] 已生成 Clash 配置: %s（%d 个节点）", generated.Path, generated.Count)
}

// applyConfig 将配置写入 task / utils 包的全局变量。
// 由于 runner 采用串行队列，同一时刻只有一个任务执行，此处无需加锁。
func applyConfig(cfg *config.Config) {
	task.Routines = cfg.Routines
	task.RandomIPNum = cfg.RandomIPNum
	task.PingTimes = cfg.PingTimes
	task.TestCount = cfg.TestCount
	task.Timeout = time.Duration(cfg.DownloadTime) * time.Second
	task.TCPPort = cfg.TCPPort
	task.URL = cfg.URL
	task.Httping = cfg.Httping
	task.HttpingStatusCode = cfg.HttpingStatusCode
	task.HttpingCFColo = cfg.HttpingCFColo
	task.HttpingCFColomap = task.MapColoMap()
	task.MinSpeed = cfg.MinSpeed
	task.IPFile = cfg.IPFile
	task.IPText = cfg.IPText
	task.Disable = cfg.Disable
	task.TestAll = cfg.TestAll

	utils.InputMaxDelay = time.Duration(cfg.MaxDelay) * time.Millisecond
	utils.InputMinDelay = time.Duration(cfg.MinDelay) * time.Millisecond
	utils.InputMaxLossRate = float32(cfg.MaxLossRate)
	utils.PrintNum = cfg.PrintNum
	output := strings.TrimSpace(cfg.Output)
	if output == "" {
		// 结果文件留空时，默认为当前时间的 CSV 文件名（yyyyMMddHHmmss.csv）
		output = time.Now().Format("20060102150405") + ".csv"
	}
	utils.Output = output
	utils.Debug = cfg.Debug
}

// collectItems 把测速数据转换为可 JSON 序列化的结果（含下载速度）。
func collectItems(set []utils.CloudflareIPData) []ResultItem {
	items := make([]ResultItem, 0, len(set))
	for _, v := range set {
		lossRate := 0.0
		if v.Sended > 0 {
			lossRate = float64(v.Sended-v.Received) / float64(v.Sended)
		}
		colo := v.Colo
		if colo == "" {
			colo = "N/A"
		}
		ip := ""
		if v.IP != nil {
			ip = v.IP.String()
		}
		items = append(items, ResultItem{
			IP:            ip,
			Sended:        v.Sended,
			Received:      v.Received,
			LossRate:      round2(lossRate),
			DelayMs:       round2(v.Delay.Seconds() * 1000),
			DownloadSpeed: round2(v.DownloadSpeed / 1024 / 1024),
			Colo:          colo,
		})
	}
	return items
}

// collectPingItems 把延迟测速结果转换为可 JSON 序列化的结果（无下载速度）。
func collectPingItems(set utils.PingDelaySet) []ResultItem {
	return collectItems([]utils.CloudflareIPData(set))
}

// filterAndSortPing 处理延迟测速结果，顺序为：
//  1. 先丢弃丢包率超过阈值的 IP（丢包率 = (已发送-已接收)/已发送）；
//  2. 再丢弃平均延迟超出 [下限, 上限] 范围的 IP；
//  3. 最后按平均延迟升序排序。
func filterAndSortPing(set utils.PingDelaySet) utils.PingDelaySet {
	maxLoss := utils.InputMaxLossRate
	minDelay := utils.InputMinDelay
	maxDelay := utils.InputMaxDelay

	filtered := make(utils.PingDelaySet, 0, len(set))
	for _, v := range set {
		// 丢包率超过阈值 -> 直接丢弃
		if v.Sended > 0 {
			loss := float32(v.Sended-v.Received) / float32(v.Sended)
			if loss > maxLoss {
				continue
			}
		}
		// 平均延迟超出范围 -> 丢弃
		if v.Delay < minDelay || v.Delay > maxDelay {
			continue
		}
		filtered = append(filtered, v)
	}

	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].Delay < filtered[j].Delay
	})
	return filtered
}

// savePingResult 把延迟测速结果保存为 PingResult，供后续「真实测速」使用。
func (r *Runner) savePingResult(cfg *config.Config, pingData utils.PingDelaySet) error {
	if r.pingStore == nil {
		return fmt.Errorf("延迟结果存储未初始化")
	}
	items := make([]config.PingResultItem, 0, len(pingData))
	for _, v := range pingData {
		lossRate := 0.0
		if v.Sended > 0 {
			lossRate = float64(v.Sended-v.Received) / float64(v.Sended)
		}
		ip := ""
		if v.IP != nil {
			ip = v.IP.String()
		}
		items = append(items, config.PingResultItem{
			IP:       ip,
			DelayMs:  round2(v.Delay.Seconds() * 1000),
			LossRate: round2(lossRate),
			Sended:   v.Sended,
			Received: v.Received,
			Colo:     v.Colo,
		})
	}
	_, err := r.pingStore.Add(&config.PingResult{
		Name:       fmt.Sprintf("%s · %s", cfg.Name, time.Now().Format("01-02 15:04:05")),
		ConfigID:   cfg.ID,
		ConfigName: cfg.Name,
		Items:      items,
	})
	return err
}

// saveSpeedResult 把完整测速结果（延迟 + 下载）保存到 SQLite，替代 CSV 文件输出。
func (r *Runner) saveSpeedResult(result *Result) error {
	if r.speedStore == nil {
		return fmt.Errorf("测速结果存储未初始化")
	}
	items := make([]config.SpeedResultItem, 0, len(result.Items))
	for _, v := range result.Items {
		items = append(items, config.SpeedResultItem{
			IP:            v.IP,
			Sended:        v.Sended,
			Received:      v.Received,
			LossRate:      v.LossRate,
			DelayMs:       v.DelayMs,
			DownloadSpeed: v.DownloadSpeed,
			Colo:          v.Colo,
		})
	}
	_, err := r.speedStore.Add(&config.SpeedResult{
		ConfigID:   result.ConfigID,
		ConfigName: result.ConfigName,
		Mode:       result.Mode,
		StartTime:  result.StartTime,
		EndTime:    result.EndTime,
		Duration:   result.Duration,
		Items:      items,
		Error:      result.Error,
	})
	return err
}

// loadPingData 从保存的延迟结果中读取 IP 列表，构造 PingDelaySet 供下载测速使用。
// pingResultID 为空时使用最新一条延迟结果。
func (r *Runner) loadPingData(pingResultID string) (utils.PingDelaySet, error) {
	if r.pingStore == nil {
		return nil, fmt.Errorf("延迟结果存储未初始化")
	}
	var pr *config.PingResult
	var err error
	if pingResultID != "" {
		pr, err = r.pingStore.Get(pingResultID)
	} else {
		pr, err = r.pingStore.Latest()
	}
	if err != nil {
		return nil, err
	}
	if len(pr.Items) == 0 {
		return nil, fmt.Errorf("延迟结果为空，请先执行「单测延迟」或「一键测速」")
	}
	set := make(utils.PingDelaySet, 0, len(pr.Items))
	for _, item := range pr.Items {
		ip := net.ParseIP(item.IP)
		if ip == nil {
			continue
		}
		set = append(set, utils.CloudflareIPData{
			PingData: &utils.PingData{
				IP:       &net.IPAddr{IP: ip},
				Sended:   item.Sended,
				Received: item.Received,
				Delay:    time.Duration(item.DelayMs) * time.Millisecond,
				Colo:     item.Colo,
			},
		})
	}
	if len(set) == 0 {
		return nil, fmt.Errorf("延迟结果中没有有效的 IP")
	}
	// 按延迟排序，确保真实测速取的是延迟最低的前 N 条
	sort.Sort(set)
	return set, nil
}

// loadRetestIPText 从指定延迟结果中按「丢包率升序、延迟升序」取前 limit 个 IP，
// 返回可直接写入 task.IPText 的逗号分隔 IP 列表。
func (r *Runner) loadRetestIPText(pingResultID string, limit int) (string, error) {
	if r.pingStore == nil {
		return "", fmt.Errorf("延迟结果存储未初始化")
	}
	set, err := r.loadPingData(pingResultID)
	if err != nil {
		return "", err
	}
	sort.SliceStable(set, func(i, j int) bool {
		li, lj := lossRate(set[i]), lossRate(set[j])
		if li != lj {
			return li < lj
		}
		return set[i].Delay < set[j].Delay
	})
	if limit <= 0 || limit > len(set) {
		limit = len(set)
	}
	ips := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		if set[i].IP != nil {
			ips = append(ips, set[i].IP.String())
		}
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("延迟结果中没有有效的 IP")
	}
	return strings.Join(ips, ","), nil
}

// lossRate 返回单条延迟结果的丢包率。
func lossRate(v utils.CloudflareIPData) float32 {
	if v.Sended <= 0 {
		return 0
	}
	return float32(v.Sended-v.Received) / float32(v.Sended)
}

// preparePingInput 在延迟测速前，把历史优选 IP 叠加到测速输入中。
// 保持原有「从 ip.txt / 指定 IP 段测速」的逻辑不变，同时把历史延迟结果里的
// 优选 IP（去重）作为精确 IP 加入本次测速，让它们持续参与延迟测试、不被丢弃。
// 返回清理函数，用于删除可能创建的临时 IP 文件。
func (r *Runner) preparePingInput(cfg *config.Config) func() {
	if r.pingStore == nil {
		return func() {}
	}
	histIPs := r.pingStore.AllIPs()
	if len(histIPs) == 0 {
		return func() {}
	}

	// 指定 IP 段模式：直接把历史 IP 追加到 IPText
	if strings.TrimSpace(cfg.IPText) != "" {
		task.IPText = strings.TrimRight(cfg.IPText, ",") + "," + strings.Join(histIPs, ",")
		return func() {}
	}

	// 文件模式：读原 IP 文件，追加历史 IP（/32 或 /128），写临时文件
	file := cfg.IPFile
	if file == "" {
		file = "ip.txt"
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return func() {}
	}

	var sb strings.Builder
	sb.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		sb.WriteByte('\n')
	}
	for _, ip := range histIPs {
		if strings.Contains(ip, ":") {
			sb.WriteString(ip + "/128\n")
		} else {
			sb.WriteString(ip + "/32\n")
		}
	}

	tmp, err := os.CreateTemp("", "cfst-ip-*.txt")
	if err != nil {
		return func() {}
	}
	if _, err := tmp.WriteString(sb.String()); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return func() {}
	}
	_ = tmp.Close()
	task.IPFile = tmp.Name()
	return func() {
		_ = os.Remove(tmp.Name())
	}
}

func round2(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}

// sendProgress 发送进度并记录当前阶段，便于实时进度回调继承阶段。
func (r *Runner) sendProgress(progress ProgressFunc, p Progress) {
	r.progressMu.Lock()
	if p.Stage != "" {
		r.progressStage = p.Stage
	} else {
		p.Stage = r.progressStage
		// 进度条输出可能晚于完成/错误消息到达，此时不再继承错误阶段
		if p.Stage == "error" || p.Stage == "done" {
			p.Stage = "pinging"
		}
	}
	r.progressMu.Unlock()
	if progress != nil {
		progress(p)
	}
}

// emitProgressFromHook 接收 cfst-core 内部进度回调，节流后推送给前端。
func (r *Runner) emitProgressFromHook(progress ProgressFunc, current, total int64) {
	if total <= 0 {
		return
	}
	now := time.Now()
	r.hookMu.Lock()
	if current < total && now.Sub(r.lastHookEmit) < 100*time.Millisecond {
		r.hookMu.Unlock()
		return
	}
	r.lastHookEmit = now
	r.hookMu.Unlock()

	r.sendProgress(progress, Progress{
		Message: "测速中",
		Percent: float64(current) * 100 / float64(total),
		Current: int(current),
		Total:   int(total),
	})
}

// emitLog 将捕获到的命令行输出行通过 onLog 回调推送出去。
func (r *Runner) emitLog(configID, line string) {
	r.mu.Lock()
	fn := r.onLog
	r.mu.Unlock()
	if fn != nil {
		fn(configID, line)
	}
}

// redirectOutput 将 os.Stdout / os.Stderr / color.Output 重定向到管道，
// 实时捕获 cfst-core 在执行过程中打印的命令行输出（延迟/下载测速提示、
// 进度条、结果表格、调试信息等），逐行通过 onLog 回调推送到前端。
// 返回一个恢复函数，调用后恢复标准输出与颜色输出。
//
// 注意：runner 采用串行队列，同一时刻仅有一个任务在执行，因此这里
// 重定向全局标准输出是安全的。cfst-core 使用 fatih/color 打印彩色信息，
// 其输出目标是 color.Output 而非 os.Stdout，因此需要一并重定向。
func (r *Runner) redirectOutput(configID string) func() {
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	oldColorOutput := color.Output
	oldNoColor := color.NoColor

	rd, wr, err := os.Pipe()
	if err != nil {
		return func() {}
	}

	os.Stdout = wr
	os.Stderr = wr
	color.Output = wr
	color.NoColor = true // 去掉 ANSI 颜色码，便于前端以纯文本展示

	go func() {
		defer rd.Close()
		scanner := bufio.NewScanner(rd)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		scanner.Split(splitOutputLines)
		for scanner.Scan() {
			line := strings.TrimRight(scanner.Text(), "\r")
			if line == "" {
				continue
			}
			r.emitLog(configID, line)
		}
	}()

	return func() {
		os.Stdout = oldStdout
		os.Stderr = oldStderr
		color.Output = oldColorOutput
		color.NoColor = oldNoColor
		_ = wr.Close()
	}
}

// splitOutputLines 在换行符处切分数据，同时把回车符也视为分隔符，
// 以便实时捕获进度条这类使用 \r 覆盖刷新的输出。
func splitOutputLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// MaxTestAllIPs 是 allip 模式允许的最大 IP 数量，由服务启动参数 -max-allip-ips 配置。
// allip 模式会把每个 CIDR 段内的所有 IP 一次性加载进内存并逐一测速，
// 对于 /12、/15 这样的大网段会产生上百万个 IP，极易导致内存耗尽（OOM）
// 使整个 Web 服务被操作系统杀死。设为 0 表示不限制（风险自负）。
var MaxTestAllIPs = 200000

// precheck 在真正执行测速前做输入校验，避免 task 包内部因
// 文件缺失、格式错误等问题调用 log.Fatal 导致进程崩溃。
func precheck(cfg *config.Config) error {
	var lines []string
	if strings.TrimSpace(cfg.IPText) != "" {
		// 直接指定 IP 段：按逗号拆分
		lines = strings.Split(cfg.IPText, ",")
	} else {
		file := cfg.IPFile
		if file == "" {
			file = "ip.txt"
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("IP 段数据文件不存在: %s（请在程序目录放置该文件，或改用「指定 IP 段」参数）", file)
		}
		lines = strings.Split(string(data), "\n")
	}

	// allip 模式：估算总 IP 数量，防止超大网段导致 OOM；上限为 0 时不限制
	if cfg.TestAll && MaxTestAllIPs > 0 {
		if n, err := estimateIPCount(lines); err != nil {
			return err
		} else if n > MaxTestAllIPs {
			return fmt.Errorf("测速全部 IP（allip）模式下共 %d 个 IP，超过安全上限 %d，请缩小 IP 段范围、调大服务参数 -max-allip-ips 或设为 0 取消限制，否则可能导致服务内存耗尽", n, MaxTestAllIPs)
		}
	}

	return precheckParams(cfg)
}

// precheckParams 校验与 IP 来源无关的参数，speed/retest 模式也适用。
func precheckParams(cfg *config.Config) error {
	// 过高的并发线程与测速次数会导致文件句柄/连接数耗尽。
	if cfg.Routines > 1000 {
		return fmt.Errorf("并发线程数 %d 过大（上限 1000），请调低「并发线程」参数", cfg.Routines)
	}
	if cfg.PingTimes > 100 {
		return fmt.Errorf("延迟测速次数 %d 过大（上限 100），请调低「延迟测速次数」参数", cfg.PingTimes)
	}
	if cfg.RandomIPNum < 1 || cfg.RandomIPNum > 100 {
		return fmt.Errorf("每段随机 IP 数 %d 超出范围（1~100），请调整「每段随机 IP 数」参数", cfg.RandomIPNum)
	}
	if cfg.ClashTopN < 1 || cfg.ClashTopN > 100 {
		return fmt.Errorf("Clash 节点数量 %d 超出范围（1~100），请调整「Clash 节点数量」参数", cfg.ClashTopN)
	}
	return nil
}

// estimateIPCount 估算给定 IP 段列表（CIDR 或单个 IP）在 allip 模式下的总 IP 数量。
// 无法解析的行会被跳过（与 task 包逻辑一致，交给后续真正执行时报错）。
func estimateIPCount(lines []string) (int, error) {
	total := 0
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		mask := ""
		ip := line
		if i := strings.IndexByte(line, '/'); i >= 0 {
			ip = line[:i]
			mask = line[i:]
		}
		if mask == "" {
			if strings.Contains(ip, ".") {
				mask = "/32"
			} else {
				mask = "/128"
			}
		}
		_, ipNet, err := net.ParseCIDR(ip + mask)
		if err != nil {
			continue
		}
		ones, bits := ipNet.Mask.Size()
		n := 1 << (bits - ones)
		if bits == 128 {
			// IPv6 段不做精确估算（数量天文数字），直接视为超大，触发保护。
			n = MaxTestAllIPs + 1
		}
		total += n
	}
	return total, nil
}
