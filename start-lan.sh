#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
GO_BIN="${GO_BIN:-$HOME/sdk/go1.22.4/bin/go}"
if [ ! -x "$GO_BIN" ]; then
  GO_BIN="go"
fi

LAN_IP="$(ipconfig getifaddr en0 2>/dev/null || ipconfig getifaddr en1 2>/dev/null || echo '127.0.0.1')"

echo "==> [1/2] 启动 Go 后端 (:18080)..."
(
  cd "$ROOT_DIR/backend"
  if [ ! -x ./bin/agentdm ]; then
    GOTOOLCHAIN=auto "$GO_BIN" build -o bin/agentdm ./cmd/server
  fi
  ./bin/agentdm
) &
BACKEND_PID=$!

echo "==> [2/2] 启动 Vue 前端 (:18081)..."
(
  cd "$ROOT_DIR/frontend"
  NODE_OPTIONS="--openssl-legacy-provider" npm run serve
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
echo "  本机访问:   http://localhost:18081"
echo "  局域网访问: http://${LAN_IP}:18081"
echo "  后端健康检查: http://localhost:18080/health"
echo "  LLM 状态检查: http://localhost:18080/v1/llm/health"
echo "  配置文件:   $ROOT_DIR/backend/.env"
echo "======================================================"
echo "按 Ctrl+C 停止服务"

wait
