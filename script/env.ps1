# 由 script/go.ps1 与 script/check.ps1 dot-source，集中一处设置 Go 环境。
# 本机 %LOCALAPPDATA%\go-build 与 D:\Temp 不可写，所有缓存/临时目录都固定在仓库内的 .tools/。
$ErrorActionPreference = 'Stop'

$Root = Split-Path -Parent $PSScriptRoot
$Tools = Join-Path $Root '.tools'
foreach ($d in 'gocache', 'gomodcache', 'gopath', 'gotmp', 'tmp') {
    $p = Join-Path $Tools $d
    if (-not (Test-Path $p)) { New-Item -ItemType Directory -Force $p | Out-Null }
}
$env:GOCACHE = Join-Path $Tools 'gocache'
$env:GOMODCACHE = Join-Path $Tools 'gomodcache'
$env:GOPATH = Join-Path $Tools 'gopath'
$env:GOTMPDIR = Join-Path $Tools 'gotmp'
# internal/backup 用 os.MkdirTemp("")，它读 TEMP/TMP；本机默认值指向不可写的 D:\Temp。
$env:TEMP = Join-Path $Tools 'tmp'
$env:TMP = Join-Path $Tools 'tmp'

$GoExe = 'D:\DEVtools\go-toolchain\go\bin\go.exe'
if (-not (Test-Path $GoExe)) { $GoExe = (Get-Command go -ErrorAction Stop).Source }
$GofmtExe = Join-Path (Split-Path -Parent $GoExe) 'gofmt.exe'
if (-not (Test-Path $GofmtExe)) { $GofmtExe = (Get-Command gofmt -ErrorAction Stop).Source }