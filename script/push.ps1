#!/usr/bin/env pwsh
# 推送分支或标签。本机 credential.helper 走 schannel 取不到凭据，Git for Windows 的
# sh 无法为 gh credential helper 建信号管道，所以这里手动取一次凭据、拼进 URL 后推送。
# token 不会出现在输出里。
#
#   script/push.ps1 feat/spec-1-remaining
#   script/push.ps1 v1.0.0
#   script/push.ps1 --delete v1.0.0
param(
    [switch]$Delete,
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$Refs
)

$ErrorActionPreference = 'Stop'
if (-not $Refs -or $Refs.Count -eq 0) {
    Write-Error '用法: script/push.ps1 [-Delete] <ref> [ref...]'
    exit 2
}

$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root
$remoteUrl = (git remote get-url origin)
if ($remoteUrl -notmatch '^https://github\.com/([^/]+/[^/]+?)(\.git)?$') {
    Write-Error "origin 不是 github https 地址: $remoteUrl"
    exit 2
}
$slug = $Matches[1] -replace '\.git$', ''
$repoUrl = "https://github.com/$slug.git"

$cred = "protocol=https`nhost=github.com`n`n" | & gh auth git-credential get 2>$null
$user = (($cred | Where-Object { $_ -like 'username=*' }) -replace '^username=', '')
$pass = (($cred | Where-Object { $_ -like 'password=*' }) -replace '^password=', '')
if (-not $user -or -not $pass) {
    Write-Error 'gh 没有返回凭据，先执行 gh auth status 确认已登录。'
    exit 1
}
$pushUrl = "https://${user}:" + [uri]::EscapeDataString($pass) + "@github.com/$slug.git"

$gitArgs = @('-c', 'http.sslBackend=openssl', 'push', '--no-verify')
if ($Delete) { $gitArgs += '--delete' }
$gitArgs += $pushUrl
$gitArgs += $Refs

$previous = $ErrorActionPreference
$ErrorActionPreference = 'Continue'   # 让原生命令的失败通过 $LASTEXITCODE 判断
& git @gitArgs 2>&1 | ForEach-Object { $_ -replace [regex]::Escape($pass), '***' }
$code = $LASTEXITCODE
$ErrorActionPreference = $previous

if ($code -ne 0) { exit $code }

& git fetch origin 2>&1 | Out-Null
exit $LASTEXITCODE