#!/usr/bin/env bash
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ARCH="$(uname -m)"

case "$ARCH" in
  x86_64|amd64)
    BIN="$DIR/bin/linux_amd64/antigravity-dashboard"
    ;;
  i386|i686|x86)
    BIN="$DIR/bin/linux_386/antigravity-dashboard"
    ;;
  *)
    echo "Unsupported Linux architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ ! -f "$BIN" ]; then
  echo "Binary not found: $BIN" >&2
  exit 1
fi

chmod +x "$BIN"
nohup "$BIN" "$@" >/dev/null 2>&1 &
echo "Antigravity Dashboard started in background (PID $!)."
