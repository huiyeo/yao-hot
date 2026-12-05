#!/usr/bin/env bash
# 提交前检查：gofmt + go vet + shellcheck（已安装时）+ 部署脚本测试 + go test。
# CI 还会跑 actionlint（只作用于 workflow 文件），本地不覆盖。
#   script/check.sh           # 全量
#   script/check.sh --quick   # 只跑 gofmt 与 go vet
set -euo pipefail
cd "$(dirname "$0")/.."

# 沙箱与本机默认缓存目录可能不可写，统一固定在仓库内（.tools/ 已 gitignore）。
export GOCACHE="${GOCACHE:-$PWD/.tools/gocache}"
export TEMP="${TEMP:-$PWD/.tools/tmp}"
export TMP="${TMP:-$PWD/.tools/tmp}"
mkdir -p "$GOCACHE" "$TEMP"

unformatted="$(git ls-files -z --cached --others --exclude-standard '*.go' | xargs -0 -r gofmt -l)"
if [ -n "$unformatted" ]; then
    echo "gofmt 未格式化的文件：" >&2
    echo "$unformatted" >&2
    exit 1
fi

go vet ./...

if [ "${1:-}" = "--quick" ]; then
    exit 0
fi

if command -v shellcheck >/dev/null 2>&1; then
    shellcheck deploy/update.sh script/update_sh_test.sh
else
    echo "跳过 shellcheck：本机未安装（CI 会运行）。" >&2
fi

bash script/update_sh_test.sh

go test ./...
