# ---- 构建阶段 ----
FROM golang:1.27-alpine AS builder

WORKDIR /build

# 先复制 go.mod 以利用 Docker 层缓存
COPY go.mod ./
# 本项目无第三方依赖，无需 go.sum；如有依赖请取消注释下一行
# COPY go.sum ./

# 复制源码并编译成静态二进制
COPY main.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /build/speedtest-backend .

# ---- 运行阶段 ----
FROM alpine:3.20

# 非 root 运行，提升安全性
RUN addgroup -S app && adduser -S app -G app

COPY --from=builder /build/speedtest-backend /usr/local/bin/speedtest-backend

USER app
EXPOSE 18080

ENTRYPOINT ["speedtest-backend"]
