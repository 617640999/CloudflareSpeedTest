# cfst-web

可视化 CF 节点测速管理服务，用于在本地对 VPS / Cloudflare 节点进行选优。

- **后端**：Go + Gin，提供配置管理、测速执行、实时进度、定时任务、配置导入导出。
- **前端**：Vue3 + Element Plus + Vite，可视化配置 cfst 命令并执行。
- **数据库**：单个 JSON 文件（`config.json`），无需并发处理（单用户使用）。

## 目录结构

```
cfst-web/
├── go.mod                     # module cfst-web，replace cfst-core => ../cfst-core
├── cmd/cfst-web/
│   ├── main.go                # 服务入口（go:embed 内嵌前端与默认 IP 段）
│   ├── assets/ip.txt          # 内嵌默认 Cloudflare IP 段
│   └── web/dist/              # 前端构建产物（由 web/ 构建后自动输出至此）
├── internal/
│   ├── api/                   # Gin 路由、WebSocket、配置导入导出
│   ├── config/                # 配置模型 + JSON 文件数据库
│   ├── runner/                # 测速执行器（调用 cfst-core）
│   └── scheduler/             # cron 定时调度（robfig/cron）
└── web/                       # Vue 前端源码
```

## 功能

- **配置管理**：增删改查测速配置，字段与 cfst 命令行参数一一对应（线程数、测速次数、测速地址、过滤条件、IP 段、开关等）。
- **可视化测速**：一键提交测速任务，通过 WebSocket 实时展示进度与结果（IP、延迟、丢包率、下载速度、地区）。
- **每段随机 IP 数**：`randomIpNum`（`-random-ip-num`）控制非 allip 模式下每个 `/24` 段随机抽取的 IP 数（段内去重，范围 1~100），用于成倍扩大候选池；allip 与 IPv6 不受影响。
- **自动生成 Clash 配置**：每次下载测速完成后，读取 `dev.yaml` 模板，按最终结果顺序取前 `clashTopN` 个节点生成 `Cloudflare-1...N`，写入 `dev.yaml` 同目录的 `yyyyMMddHHmmss.yaml`；原模板不会被修改。
- **定时任务**：每个配置可绑定 cron 表达式（6 段式，含秒），定时自动测速。
- **导出/导入**：`GET /api/export` 下载整个 SQLite 数据库，`GET /api/export/csv/:type` 下载配置/延迟结果/测速结果的 CSV，`POST /api/import` 导入数据库（支持追加或覆盖）。

## API 一览

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/configs` | 配置列表 |
| POST | `/api/configs` | 新建配置 |
| GET | `/api/configs/:id` | 获取单个配置 |
| PUT | `/api/configs/:id` | 更新配置 |
| DELETE | `/api/configs/:id` | 删除配置 |
| GET | `/api/export` | 导出整个 SQLite 数据库 |
| GET | `/api/export/csv/configs` | 导出测速配置 CSV |
| GET | `/api/export/csv/ping` | 导出延迟测速结果 CSV |
| GET | `/api/export/csv/speed` | 导出最终测速结果 CSV |
| GET | `/api/clash/download/:filename` | 下载自动生成的 Clash YAML |
| POST | `/api/speed-results/:id/clash` | 按指定历史测速结果手动生成 Clash YAML |
| POST | `/api/import` | 导入数据库（`?replace=1` 覆盖） |
| POST | `/api/run` | 提交测速任务 |
| GET | `/api/status` | 当前测速状态 |
| POST | `/api/scheduler/reload` | 重新加载定时任务 |
| GET | `/api/ws` | WebSocket 实时进度 |
| GET | `/healthz` | 健康检查 |

## 构建与运行

```bash
# 1. 构建前端（产物自动输出到 cmd/cfst-web/web/dist）
cd web
npm install
npm run build
cd ..

# 2. 编译后端
go build -o cfst-web ./cmd/cfst-web

# 3. 运行（allip 上限默认 20 万 IP，0 表示不限制）
./cfst-web -addr :8080 -db cfst.db -max-allip-ips 200000
```

- `-addr`：HTTP 监听地址，默认 `:8080`。
- `-db`：SQLite 数据库路径，默认 `cfst.db`。
- `-max-allip-ips`：`allip` 模式允许的最大 IP 数量，默认 `200000`；设为 `0` 取消限制（大网段有内存耗尽风险）。

浏览器打开 `http://localhost:8080`。

## 开发模式

```bash
# 终端 1：启动后端（纯 API）
cd cfst-web && go run ./cmd/cfst-web

# 终端 2：启动前端 dev server（已配置 /api、/ws 代理）
cd cfst-web/web && npm run dev
```

访问 `http://localhost:5173`，改动前端会热更新。

## 对接 speedtest-backend

在配置里把「测速地址」填为自建后端的地址即可，例如：

```
https://你的域名/test/data.bin?size=10
```

这样下载测速走的是你自己的 VPS + Cloudflare 中转链路，结果更贴合实际使用场景。
