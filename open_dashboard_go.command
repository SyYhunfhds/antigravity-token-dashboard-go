#!/usr/bin/env bash
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ARCH="$(uname -m)"

case "$ARCH" in
  arm64|aarch64)
    BIN="$DIR/bin/darwin_arm64/antigravity-dashboard"
    ;;
  x86_64|amd64)
    BIN="$DIR/bin/darwin_amd64/antigravity-dashboard"
    ;;
  *)
    echo "不支持的 macOS 架构：$ARCH" >&2
    exit 1
    ;;
esac

if [ ! -f "$BIN" ]; then
  echo "未找到可执行文件：$BIN" >&2
  exit 1
fi

chmod +x "$BIN"
xattr -d com.apple.quarantine "$BIN" 2>/dev/null || true

cd "$DIR"
nohup "$BIN" "$@" >/dev/null 2>&1 &
echo "Antigravity 看板已在后台启动（PID $!，架构：$ARCH）。"
echo "如浏览器未自动打开，请访问：http://127.0.0.1:18765/index.html"
