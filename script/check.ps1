#!/usr/bin/env pwsh
# 提交前检查：gofmt + go vet + go test。CI 跑的是同一组命令。
#   script/check.ps1            # 全量
#   script/check.ps1 -Quick     # 只跑 gofmt 与 go vet
param([switch]$Quick)

. "$PSScriptRoot/env.ps1"
Set-Location $Root

$unformatted = git ls-files --cached --others --exclude-standard '*.go' | ForEach-Object {
    $out = & $GofmtExe -l $_
    if ($out) { $out }
}
if ($unformatted) {
    Write-Host 'gofmt 未格式化的文件：' -ForegroundColor Red
    $unformatted | ForEach-Object { Write-Host "  $_" }
    exit 1
}

& $GoExe vet ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

if ($Quick) { exit 0 }

& $GoExe test ./...
exit $LASTEXITCODE