#!/usr/bin/env pwsh
# 在仓库内运行任意 go 命令，例如：
#   script/go.ps1 test ./...
#   script/go.ps1 vet ./internal/store
#   script/go.ps1 build ./cmd/yao-hot
. "$PSScriptRoot/env.ps1"

if ($args.Count -eq 0) {
    & $GoExe version
    exit $LASTEXITCODE
}
& $GoExe @args
exit $LASTEXITCODE