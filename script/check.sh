#!/usr/bin/env bash
# 提交前检查：gofmt + go vet + go test。CI 跑的是同一组命令。
#   script/check.sh           # 全量
#   script/check.sh --quick   # 只跑 gofmt 与 go vet
set -euo pipefail
cd "$(dirname "$0")/.."

unformatted="$(git ls-files -z '*.go' | xargs -0 -r gofmt -l)"
if [ -n "$unformatted" ]; then
    echo "gofmt 未格式化的文件：" >&2
    echo "$unformatted" >&2
    exit 1
fi

go vet ./...

if [ "${1:-}" = "--quick" ]; then
    exit 0
fi

go test ./...
