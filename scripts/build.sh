#!/usr/bin/env bash
# 构建单二进制：前端产物内嵌进 Go 可执行文件，运行时只需要 SQLite 文件。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

if [ ! -d node_modules ]; then
  npm ci
fi

npm run build

rm -rf server/webdist
cp -r dist server/webdist

mkdir -p bin
(cd server && CGO_ENABLED=0 go build -tags embedweb -trimpath -o "$ROOT/bin/todo-sync" .)

echo "已生成 $ROOT/bin/todo-sync"
