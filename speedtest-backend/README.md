# speedtest-backend

自建 CF 测速下载后端。给 cfst（CloudflareSpeedTest）提供真实、可计量的 HTTP 下载测速数据源。

## 功能

只提供一个接口：

```
GET /test/data.bin?size=N
```

- `size`：要生成的数据大小，单位 **MB**，取值范围 **1~1024**。
- 服务端会随机生成 `N` MB 的二进制数据流式返回，供 cfst 做下载测速。
- 参数非法（非整数、越界）返回 `400`。

另有 `GET /healthz` 健康检查。

## 本地运行

```bash
go run . -addr :18080
```

默认监听 `:18080`。验证：

```bash
curl -o /dev/null -w "%{size_download} bytes\n" "http://localhost:18080/test/data.bin?size=10"
# 应输出 10485760 bytes（10 MB）
```

## 部署链路

```
speedtest-backend (:18080)
        │
        ▼
nginx 反向代理
        │
        ▼
个人域名（DNS 解析委派给 Cloudflare）
        │
        ▼
Cloudflare 中转
        │
        ▼
回源到你的 VPS
```

## nginx 反代示例

```nginx
server {
    listen 80;
    server_name speedtest.example.com;   # 你的个人域名

    location /test/ {
        proxy_pass http://127.0.0.1:18080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;

        # 关键：禁止缓存测速数据，否则下载速度会失真
        proxy_cache off;
        proxy_buffering off;
        proxy_request_buffering off;
    }
}
```

## Cloudflare 注意事项

1. **DNS**：把域名解析委派给 Cloudflare（NS 指向 CF），并开启代理（橙色云朵）以实现 CF 中转回源。
2. **缓存规则**：在 CF 后台给 `speedtest.example.com/test/*` 添加一条 `Cache Rules` → `Bypass cache`，避免 CF 边缘节点把测速二进制缓存住，否则后续请求直接命中缓存、测出的是边缘回源速度而非真实链路速度。
3. **SSL**：建议开启 CF 的 Flexible/Full 模式，让测速走 HTTPS（cfst 默认端口 443）。
4. **回源端口**：若 VPS 上 nginx 非 80/443，可在 CF 的 Origin Rules 里指定回源端口。

## 在 cfst / cfst-web 中使用

把测速地址（`-url`）指向该服务即可：

```
https://speedtest.example.com/test/data.bin?size=10
```

`size` 建议填 10~50 MB，兼顾测速时长与结果稳定性。
