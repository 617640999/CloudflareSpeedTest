// Package main 是 CF 节点测速 Web 服务的入口。
// 启动一个常驻后台的 HTTP 服务，通过 Web 界面配置并执行测速任务。
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"cfst-web/internal/api"
	"cfst-web/internal/config"
	"cfst-web/internal/runner"
	"cfst-web/internal/scheduler"
)

// webDist 嵌入前端构建产物。若未构建前端（目录为空），则回退到仅 API 模式。
//
//go:embed all:web/dist
var webDist embed.FS

// defaultIPFile 内置的默认 Cloudflare IP 段数据（开箱即用）。
//
//go:embed assets/ip.txt
var defaultIPFile []byte

func main() {
	var (
		addr      = flag.String("addr", ":8080", "HTTP 服务监听地址")
		dbFile    = flag.String("db", "cfst.db", "SQLite 数据库文件路径（所有数据统一存于此，迁移时复制该文件即可）")
		maxAllIPs = flag.Int("max-allip-ips", 200000, "allip 模式允许的最大 IP 数量，0 表示不限制（有内存耗尽风险）")
	)
	flag.Parse()
	runner.MaxTestAllIPs = *maxAllIPs
	if *maxAllIPs == 0 {
		log.Printf("[info] allip IP 数量上限: 不限制")
	} else {
		log.Printf("[info] allip IP 数量上限: %d", *maxAllIPs)
	}

	// 0. 若工作目录没有 ip.txt，则自动写入内置的默认 Cloudflare IP 段
	ensureDefaultIPFile()

	// 1. 打开 SQLite 数据库（程序退出时自动关闭）
	if dir := filepath.Dir(*dbFile); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	db, err := config.OpenDB(*dbFile)
	if err != nil {
		log.Fatalf("[fatal] 初始化数据库失败: %v", err)
	}
	defer db.Close()
	log.Printf("[info] SQLite 数据库: %s", *dbFile)

	// 1.1 一次性迁移旧格式数据（config.json / ping-results/*.json / *.csv）
	config.MigrateLegacy(db, "config.json", "ping-results")

	// 2. 初始化各存储（配置 / 延迟结果 / 测速结果）
	store := config.NewStore(db)
	pingStore := config.NewPingResultStore(db)
	speedStore := config.NewSpeedResultStore(db)

	// 3. 初始化测速执行器
	r := runner.NewRunner(pingStore, speedStore)

	// 4. 初始化定时调度器
	sch := scheduler.NewScheduler(store, r)
	if err := sch.Reload(); err != nil {
		log.Printf("[warn] 加载定时任务失败: %v", err)
	}

	// 5. 初始化 HTTP 服务
	server := api.NewServer(store, pingStore, speedStore, r, sch)

	// 6. 准备前端静态资源
	var staticFS http.FileSystem
	sub, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		log.Printf("[warn] 未找到内嵌前端资源，将以纯 API 模式运行: %v", err)
	} else {
		if entries, e := fs.ReadDir(sub, "."); e == nil && len(entries) > 0 {
			staticFS = http.FS(sub)
			log.Printf("[info] 已加载内嵌前端资源 (%d 项)", len(entries))
		} else {
			log.Printf("[warn] 前端资源为空，将以纯 API 模式运行")
		}
	}

	router := server.SetupRouter(staticFS)

	// 7. 启动 HTTP 服务，并监听退出信号优雅关闭（触发 db.Close）
	srv := &http.Server{Addr: *addr, Handler: router}
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Printf("[info] 收到退出信号，正在关闭服务...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("[info] CF 节点测速 Web 服务启动: http://localhost%s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "服务启动失败: %v\n", err)
		os.Exit(1)
	}
	log.Printf("[info] 服务已退出")
}

// ensureDefaultIPFile 若当前目录不存在 ip.txt，则写入内置的默认 Cloudflare IP 段，
// 避免用户首次运行因缺少 ip.txt 而无法测速。
func ensureDefaultIPFile() {
	const name = "ip.txt"
	if _, err := os.Stat(name); err == nil {
		return // 已存在，不覆盖
	}
	if err := os.WriteFile(name, defaultIPFile, 0o644); err != nil {
		log.Printf("[warn] 写入默认 %s 失败: %v", name, err)
		return
	}
	log.Printf("[info] 已生成默认 IP 段文件 %s（%d 字节）", name, len(defaultIPFile))
}
