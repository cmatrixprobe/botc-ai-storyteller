#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
GO_BIN="${GO_BIN:-go}"

if command -v ipconfig >/dev/null 2>&1; then
  LAN_IP="$(ipconfig getifaddr en0 2>/dev/null || ipconfig getifaddr en1 2>/dev/null || echo '127.0.0.1')"
elif command -v hostname >/dev/null 2>&1; then
  LAN_IP="$(hostname -I 2>/dev/null | awk '{print $1}' || echo '127.0.0.1')"
else
  LAN_IP="127.0.0.1"
fi

echo "==> [1/2] 构建并启动 Go 后端 (:18080)..."
(
  cd "$ROOT_DIR/backend"
  "$GO_BIN" build -o bin/agentdm ./cmd/server
  HTTP_ADDR="${HTTP_ADDR:-:18080}" ./bin/agentdm
) &
BACKEND_PID=$!

echo "==> [2/2] 启动 Vue 前端 (:18081)..."
(
  cd "$ROOT_DIR/frontend"
  NODE_OPTIONS="--openssl-legacy-provider" VUE_APP_API_PORT="${VUE_APP_API_PORT:-18080}" npm run serve
) &
FRONTEND_PID=$!

cleanup() {
  echo ""
  echo "==> 正在停止前后端服务..."
  kill "$BACKEND_PID" "$FRONTEND_PID" 2>/dev/null || true
}
trap cleanup INT TERM EXIT

sleep 2
echo ""
echo "======================================================"
echo "  血染钟楼 AI 说书人局域网服务已启动"
echo "  本机访问:     http://localhost:18081"
echo "  局域网访问:   http://${LAN_IP}:18081"
echo "  后端健康检查: http://localhost:18080/health"
echo "  配置文件:     $ROOT_DIR/backend/.env"
echo "======================================================"
echo "按 Ctrl+C 停止服务"

wait
