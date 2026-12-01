// Package main 是 CF 节点测速 Web 服务的入口。
// 启动一个常驻后台的 HTTP 服务，通过 Web 界面配置并执行测速任务。
package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"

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
		addr     = flag.String("addr", ":8080", "HTTP 服务监听地址")
		dataFile = flag.String("data", "config.json", "配置文件数据库路径（JSON 文件）")
	)
	flag.Parse()

	// 0. 若工作目录没有 ip.txt，则自动写入内置的默认 Cloudflare IP 段
	ensureDefaultIPFile()

	// 1. 初始化配置存储
	if dir := filepath.Dir(*dataFile); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	store := config.NewStore(*dataFile)

	// 2. 初始化测速执行器
	r := runner.NewRunner()

	// 3. 初始化定时调度器
	sch := scheduler.NewScheduler(store, r)
	if err := sch.Reload(); err != nil {
		log.Printf("[warn] 加载定时任务失败: %v", err)
	}

	// 4. 初始化 HTTP 服务
	server := api.NewServer(store, r, sch)

	// 5. 准备前端静态资源
	var staticFS http.FileSystem
	sub, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		log.Printf("[warn] 未找到内嵌前端资源，将以纯 API 模式运行: %v", err)
	} else {
		// 检查 dist 目录是否非空
		if entries, e := fs.ReadDir(sub, "."); e == nil && len(entries) > 0 {
			staticFS = http.FS(sub)
			log.Printf("[info] 已加载内嵌前端资源 (%d 项)", len(entries))
		} else {
			log.Printf("[warn] 前端资源为空，将以纯 API 模式运行")
		}
	}

	router := server.SetupRouter(staticFS)

	log.Printf("[info] CF 节点测速 Web 服务启动: http://localhost%s", *addr)
	log.Printf("[info] 配置文件: %s", *dataFile)

	if err := http.ListenAndServe(*addr, router); err != nil {
		fmt.Fprintf(os.Stderr, "服务启动失败: %v\n", err)
		os.Exit(1)
	}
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
