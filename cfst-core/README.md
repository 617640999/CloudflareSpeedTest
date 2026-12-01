# cfst-core

Cloudflare CDN 节点测速核心，源自上游 [XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest) v2.3.5。

本目录是纯命令行工具 `cfst`，测试 Cloudflare CDN 所有 IP 的延迟与速度，获取最快 IP（IPv4 + IPv6）。

## 目录结构

```
cfst-core/
├── go.mod          # module cfst-core
├── main.go         # CLI 入口
├── task/           # 测速核心：tcping / httping / download / ip
├── utils/          # 工具：csv / color / progress
├── ip.txt          # IPv4 段数据
└── ipv6.txt        # IPv6 段数据
```

## 构建

```bash
go build -o cfst .
```

## 使用

```bash
./cfst -f ip.txt -url "https://你的域名/test/data.bin?size=10"
```

完整参数见 `./cfst -h`，或参考上游 README。

## 被 cfst-web 引用

`cfst-web` 通过 `replace cfst-core => ../cfst-core` 直接引用本模块的 `task` 与 `utils` 包，
因此本模块的导出符号（全局变量与函数）是其调用接口，请勿随意改动。

## 致谢

核心算法版权归上游 [XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest)（MIT License）。
