# CloudflareSpeedTest（多模块改造版）

本项目基于上游 [XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest) v2.3.5 fork 而来，用于「自选优选 IP」测试 Cloudflare CDN 节点的延迟与速度。

在保留原版 `cfst` 测速核心的基础上，本仓库拆分为三个独立模块：

```
.
├── cfst-core/          纯测速核心（CLI 版 cfst，源自上游 v2.3.5）
├── speedtest-backend/  自建下载测速后端（提供真实下载数据源）
├── cfst-web/           可视化测速管理服务（Web 后端 + 前端）
├── script/             上游配套脚本（DDNS、Hosts、3proxy 等）
└── LICENSE / .github   上游许可证与 Issue 模板
```

---

## 模块说明

### 1. `cfst-core` — 纯测速核心

- 源自上游 v2.3.5 的 `main.go` + `task/` + `utils/`，编译产物为命令行工具 `cfst`。
- 独立 Go 模块（`module cfst-core`），可单独编译运行，也可被 `cfst-web` 以本地 `replace` 方式引用。
- 详细用法见原版说明（`-h` 或上游 README）。

### 2. `speedtest-backend` — 自建下载测速后端

- 极简 HTTP 服务，仅一个接口 `GET /test/data.bin?size=N`（`N` 为 1~1024 MB）。
- 用于给 cfst 提供**真实、可计量**的下载测速数据源。
- 典型链路：`speedtest-backend` → nginx 反代 → 个人域名 → Cloudflare 中转 → 回源 VPS。
- 详见 [`speedtest-backend/README.md`](speedtest-backend/README.md)。

### 3. `cfst-web` — 可视化测速管理服务

- **后端**（Go + Gin）：配置 CRUD、测速执行、WebSocket 实时进度、cron 定时任务、配置导入导出。
- **前端**（Vue3 + Element Plus + Vite）：可视化配置 cfst 命令、执行测速、查看结果、cron 定时。
- 使用一个 **JSON 文件作为文件数据库**（单用户使用，无需并发处理）。
- 通过本地 `replace cfst-core => ../cfst-core` 引用测速核心。
- 详见 [`cfst-web/README.md`](cfst-web/README.md)。

---

## 快速开始

### 构建 cfst-core（命令行工具）

```bash
cd cfst-core
go build -o cfst .
./cfst -f ip.txt -url "https://你的域名/test/data.bin?size=10"
```

### 运行 speedtest-backend

```bash
cd speedtest-backend
go run . -addr :18080
```

### 运行 cfst-web

```bash
# 1. 构建前端（产物自动输出到后端 embed 目录）
cd cfst-web/web
npm install
npm run build

# 2. 编译并启动后端（含内嵌前端）
cd ..
go build -o cfst-web ./cmd/cfst-web
./cfst-web -addr :8080 -data config.json
```

浏览器访问 `http://localhost:8080` 即可使用可视化测速界面。

---

## 致谢

测速核心算法版权归上游 [XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest)（MIT License）所有。本仓库仅在此基础上做了目录拆分与 Web 化封装。

> 原版项目介绍：测试 Cloudflare CDN 所有 IP 的延迟与速度，获取最快 IP（IPv4 + IPv6），用于「自选优选 IP」。
