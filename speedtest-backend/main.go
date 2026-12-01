// Package main 是一个极简的自建测速后端服务。
//
// 它只提供一个 GET 接口 /test/data.bin，用于给 cfst（CloudflareSpeedTest）做下载测速。
// 客户端通过 ?size=N 指定要生成的数据大小（单位 MB，N 取值 1~1024），
// 服务端会在内存中随机生成 N MB 的二进制数据并流式返回。
//
// 典型部署链路：
//
//	speedtest-backend(:18080)  -->  nginx 反向代理  -->  个人域名  -->  Cloudflare(解析委派+中转)  -->  回源 VPS
//
// 这样 cfst 即可使用类似 https://你的域名/test/data.bin?size=10 的地址进行真实的 HTTP 下载测速。
package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
)

const (
	// minSize / maxSize 是允许的 size 取值范围（MB）。
	minSize = 1
	maxSize = 1024

	// chunkSize 是单次生成的随机数据块大小（1 MB）。
	chunkSize = 1 << 20 // 1 MiB
)

var (
	// randomChunk 是一个预先填充好的 1 MB 随机数据块。
	// 流式输出时循环复用这一块数据，避免为超大文件一次性分配内存。
	randomChunk []byte
)

func main() {
	addr := flag.String("addr", ":18080", "HTTP 服务监听地址")
	flag.Parse()

	// 预生成 1 MB 随机数据块
	randomChunk = make([]byte, chunkSize)
	if _, err := rand.Read(randomChunk); err != nil {
		log.Fatalf("生成随机数据块失败: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/test/data.bin", handleDataBin)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	log.Printf("[info] 测速后端服务启动: http://localhost%s", *addr)
	log.Printf("[info] 下载测速地址: http://localhost%s/test/data.bin?size=10", *addr)

	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}

// handleDataBin 处理 /test/data.bin 请求，返回 size MB 的随机二进制数据。
func handleDataBin(w http.ResponseWriter, r *http.Request) {
	// 仅允许 GET / HEAD
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	// 解析并校验 size 参数
	sizeMB, err := strconv.Atoi(r.URL.Query().Get("size"))
	if err != nil || sizeMB < minSize || sizeMB > maxSize {
		http.Error(w, fmt.Sprintf("参数 size 无效：必须是 %d~%d 之间的整数（单位 MB）", minSize, maxSize), http.StatusBadRequest)
		return
	}

	total := sizeMB * chunkSize

	// 关键：禁止缓存，避免 Cloudflare 或 nginx 把二进制数据缓存起来导致测速失真。
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(total))
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")

	// HEAD 请求只返回响应头，不返回数据体。
	if r.Method == http.MethodHead {
		return
	}

	// 循环写入预生成的随机数据块，直到达到 total 大小。
	written := 0
	for written < total {
		n := total - written
		if n > chunkSize {
			n = chunkSize
		}
		if _, err := w.Write(randomChunk[:n]); err != nil {
			// 客户端中断下载（例如测速结束主动断开），直接返回即可。
			return
		}
		written += n
	}
}
