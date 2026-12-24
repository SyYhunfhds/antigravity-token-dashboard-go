#!/usr/bin/env bash
set -euo pipefail

# 在 macOS 本机使用 CGO_ENABLED=1 编译原生 Cocoa 状态栏托盘版
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$DIR"

RAW_ARCH="$(uname -m)"
case "$RAW_ARCH" in
  arm64|aarch64)
    ARCH="arm64"
    ;;
  x86_64|amd64)
    ARCH="amd64"
    ;;
  *)
    echo "Unsupported macOS architecture: $RAW_ARCH" >&2
    exit 1
    ;;
esac

if command -v pnpm >/dev/null 2>&1 && [ -d "$DIR/web" ]; then
  echo "Building React frontend (web/) ..."
  pnpm --dir web build
  rm -rf assets/dashboard/*
  mkdir -p assets/dashboard
  cp -R web/dist/* assets/dashboard/
fi

mkdir -p "bin/darwin_${ARCH}"

if command -v gf >/dev/null 2>&1; then
  echo "Building native macOS tray binary (darwin/${ARCH}, CGO_ENABLED=1) via gf build ..."
  CGO_ENABLED=1 gf build --system darwin --arch "$ARCH" --cgo --extra '-trimpath -ldflags="-s -w"'
else
  echo "Building native macOS tray binary (darwin/${ARCH}, CGO_ENABLED=1) via go build ..."
  CGO_ENABLED=1 GOOS=darwin GOARCH="$ARCH" go build -trimpath -ldflags="-s -w" -o "bin/darwin_${ARCH}/antigravity-dashboard" .
fi

chmod +x "bin/darwin_${ARCH}/antigravity-dashboard"
echo "构建完成：bin/darwin_${ARCH}/antigravity-dashboard（已启用 macOS 原生顶部状态栏托盘图标）"
