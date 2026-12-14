#!/usr/bin/env bash
# 一键启动：没有二进制就先构建，然后用 SQLite 启动单进程服务。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

if [ ! -x bin/todo-sync ] || [ "${REBUILD:-0}" = "1" ]; then
  bash scripts/build.sh
fi

mkdir -p data
export PORT="${PORT:-8080}"
export DB_PATH="${DB_PATH:-$ROOT/data/todo.db}"
export WEB_DIR="${WEB_DIR:-$ROOT/dist}"

echo "启动 http://localhost:${PORT}  （数据库：${DB_PATH}）"
exec bin/todo-sync "$@"
