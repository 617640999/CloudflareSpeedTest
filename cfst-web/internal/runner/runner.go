// Package runner 封装测速核心逻辑，把 cfst-core 的 task 包全局变量参数化，
// 通过串行队列保证同一时刻只有一个测速任务在执行，从而避免并发修改全局状态。
//
// 重要：本包只负责「设置参数 -> 调用 task 核心 -> 收集结果」，不改动 task 包内部算法。
package runner

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"cfst-core/task"
	"cfst-core/utils"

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

// Result 一次完整测速的结果。
type Result struct {
	ConfigID   string       `json:"configId"`
	ConfigName string       `json:"configName"`
	StartTime  time.Time    `json:"startTime"`
	EndTime    time.Time    `json:"endTime"`
	Duration   string       `json:"duration"`
	Items      []ResultItem `json:"items"`
	Output     string       `json:"output"` // 结果 CSV 文件路径
	Error      string       `json:"error"`  // 错误信息（如有）
}

// Progress 测速过程中的进度信息，用于实时反馈。
type Progress struct {
	Stage   string  `json:"stage"`   // 阶段：idle / pinging / downloading / done / error
	Message string  `json:"message"` // 描述信息
	Percent float64 `json:"percent"` // 进度百分比 0~100（粗略估算）
}

// ProgressFunc 进度回调。
type ProgressFunc func(p Progress)

// Runner 测速执行器，内部维护一个串行队列。
type Runner struct {
	mu        sync.Mutex
	running   bool
	queue     []*queuedJob
	onJobDone func(*Result)
}

type queuedJob struct {
	cfg      *config.Config
	progress ProgressFunc
	done     chan *Result
}

// NewRunner 创建执行器。
func NewRunner() *Runner {
	return &Runner{queue: make([]*queuedJob, 0)}
}

// SetOnJobDone 设置任务完成回调（供 scheduler 或 API 记录历史）。
func (r *Runner) SetOnJobDone(fn func(*Result)) {
	r.mu.Lock()
	r.onJobDone = fn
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

// Run 提交一个测速任务，若当前有任务在执行则排队。
// progress 为可选的进度回调（可为 nil）。返回结果 channel，测速完成后会向其中写入结果。
func (r *Runner) Run(ctx context.Context, cfg *config.Config, progress ProgressFunc) <-chan *Result {
	job := &queuedJob{cfg: cfg, progress: progress, done: make(chan *Result, 1)}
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
			r.mu.Unlock()
			return
		}
		job := r.queue[0]
		r.queue = r.queue[1:]
		r.mu.Unlock()

		result := r.execute(ctx, job.cfg, job.progress)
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
func (r *Runner) execute(ctx context.Context, cfg *config.Config, progress ProgressFunc) (result *Result) {
	result = &Result{
		ConfigID:   cfg.ID,
		ConfigName: cfg.Name,
		StartTime:  time.Now(),
	}
	defer func() {
		result.EndTime = time.Now()
		result.Duration = result.EndTime.Sub(result.StartTime).Round(time.Millisecond).String()
		if rec := recover(); rec != nil {
			result.Error = fmt.Sprintf("测速异常: %v", rec)
		}
	}()

	// 0. 预校验：避免 task 包内部的 log.Fatal 导致整个 Web 服务崩溃
	if err := precheck(cfg); err != nil {
		result.Error = err.Error()
		log.Printf("[runner] 测速预校验失败: %v", err)
		send(progress, Progress{Stage: "error", Message: result.Error, Percent: 0})
		return result
	}

	// 1. 将配置写入 task / utils 全局变量
	applyConfig(cfg)

	// 2. 进度：开始
	send(progress, Progress{Stage: "pinging", Message: "开始延迟测速", Percent: 0})

	// 3. 延迟测速 + 过滤
	task.InitRandSeed()
	pingData := task.NewPing().Run().FilterDelay().FilterLossRate()

	send(progress, Progress{Stage: "pinging", Message: fmt.Sprintf("延迟测速完成，可用 IP %d 个", len(pingData)), Percent: 50})

	// 3.1 若过滤后没有任何可用 IP，给出明确提示而非静默跳过
	if len(pingData) == 0 {
		result.Error = "延迟测速后没有找到满足条件的 IP。请检查过滤条件是否过严（如匹配地区、延迟上限、丢包率上限），或测速地址是否可用。"
		log.Printf("[runner] 测速完成但无满足条件的 IP，配置: %+v", cfg)
		send(progress, Progress{Stage: "error", Message: result.Error, Percent: 50})
		return result
	}

	// 4. 下载测速
	send(progress, Progress{Stage: "downloading", Message: "开始下载测速", Percent: 55})
	speedData := task.TestDownloadSpeed(pingData)

	send(progress, Progress{Stage: "downloading", Message: fmt.Sprintf("下载测速完成，结果 %d 条", len(speedData)), Percent: 90})

	// 5. 输出文件
	utils.ExportCsv(speedData)
	result.Output = utils.Output

	// 6. 收集结果
	result.Items = collectItems(speedData)

	send(progress, Progress{Stage: "done", Message: "测速完成", Percent: 100})
	return result
}

// applyConfig 将配置写入 task / utils 包的全局变量。
// 由于 runner 采用串行队列，同一时刻只有一个任务执行，此处无需加锁。
func applyConfig(cfg *config.Config) {
	task.Routines = cfg.Routines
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
	utils.Output = cfg.Output
	utils.Debug = cfg.Debug
}

// collectItems 把 utils.DownloadSpeedSet 转换为可 JSON 序列化的结果。
func collectItems(set utils.DownloadSpeedSet) []ResultItem {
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

func round2(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}

func send(progress ProgressFunc, p Progress) {
	if progress != nil {
		progress(p)
	}
}

// maxTestAllIPs 是 allip 模式允许的最大 IP 数量。
// allip 模式会把每个 CIDR 段内的所有 IP 一次性加载进内存并逐一测速，
// 对于 /12、/15 这样的大网段会产生上百万个 IP，极易导致内存耗尽（OOM）
// 使整个 Web 服务被操作系统杀死。因此这里设置一个保护上限。
const maxTestAllIPs = 200000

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

	// allip 模式：估算总 IP 数量，防止超大网段导致 OOM
	if cfg.TestAll {
		if n, err := estimateIPCount(lines); err != nil {
			return err
		} else if n > maxTestAllIPs {
			return fmt.Errorf("测速全部 IP（allip）模式下共 %d 个 IP，超过安全上限 %d，请缩小 IP 段范围或关闭 allip 选项，否则会导致服务内存耗尽", n, maxTestAllIPs)
		}
	}

	// 参数合理性校验：过高的并发线程与测速次数会导致文件句柄/连接数耗尽。
	if cfg.Routines > 1000 {
		return fmt.Errorf("并发线程数 %d 过大（上限 1000），请调低「并发线程」参数", cfg.Routines)
	}
	if cfg.PingTimes > 20 {
		return fmt.Errorf("延迟测速次数 %d 过大（上限 20），请调低「延迟测速次数」参数，默认 4 即可", cfg.PingTimes)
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
			n = maxTestAllIPs + 1
		}
		total += n
	}
	return total, nil
}
