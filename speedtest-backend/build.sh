#!/usr/bin/env bash
# speedtest-backend 一键构建脚本
# 用法：./build.sh [镜像名] [标签]
#   默认：镜像名 speedtest-backend，标签 latest
#
# 说明：
#   1. 校验环境（docker 可用）
#   2. 多阶段构建镜像（go 编译 -> alpine 运行，最终镜像极小）
#   3. 构建完成后提示运行命令

set -euo pipefail

# 镜像名与标签（可通过参数覆盖）
IMAGE_NAME="${1:-speedtest-backend}"
IMAGE_TAG="${2:-latest}"

# 构建时间（用于镜像标签/信息）
BUILD_TIME="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"

# 脚本所在目录即 speedtest-backend 项目根目录
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "=============================================="
echo " speedtest-backend 一键打包构建"
echo "=============================================="
echo "  镜像:      ${IMAGE_NAME}:${IMAGE_TAG}"
echo "  项目目录:  ${SCRIPT_DIR}"
echo "  构建时间:  ${BUILD_TIME}"
echo "=============================================="

# 1. 校验 docker 是否可用
if ! command -v docker >/dev/null 2>&1; then
  echo "[错误] 未检测到 docker 命令，请先安装 Docker。" >&2
  exit 1
fi

# 2. 进入项目目录，执行多阶段构建
echo ""
echo ">>> 开始构建镜像 ..."
docker build \
  --build-arg BUILD_TIME="${BUILD_TIME}" \
  -t "${IMAGE_NAME}:${IMAGE_TAG}" \
  -f "${SCRIPT_DIR}/Dockerfile" \
  "${SCRIPT_DIR}"

echo ""
echo ">>> 构建完成 ✅"
docker images "${IMAGE_NAME}:${IMAGE_TAG}"

echo ""
echo "=============================================="
echo " 运行方式（监听 18080 端口）："
echo "   docker run -d --name speedtest-backend -p 18080:18080 ${IMAGE_NAME}:${IMAGE_TAG}"
echo ""
echo " 测速地址验证："
echo "   curl -o /dev/null -s -w '%{http_code} %{size_download}B\\n' http://localhost:18080/test/data.bin?size=10"
echo "=============================================="
