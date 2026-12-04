# 开发环境事实

本机（Windows 11）上会让 agent 走弯路的几条事实。凡是能被脚本固定的，都已经固定在 `script/` 里；这里只记录脚本替你决定的原因，以及查不到的坑。

## Go

- 工具链在 `D:\DEVtools\go-toolchain\go\bin\go.exe`（go1.27.1），不在 PATH。
- `%LOCALAPPDATA%\go-build` 与 `%USERPROFILE%\go\pkg\mod` 不可写；所有缓存固定在仓库内 `.tools/`（已 gitignore）。
- 直接用 `script/go.ps1 <go 子命令>`，它设好 `GOCACHE`、`GOMODCACHE`、`GOPATH`、`GOTMPDIR`、`TEMP`、`TMP`。
- 提交前跑 `script/check.ps1`（gofmt + go vet + go test），与 CI 同一组命令。

## 临时目录

`internal/backup` 用 `os.MkdirTemp("")`，它读 `TEMP`/`TMP`。本机这两个变量指向 `D:\Temp`，而向那里建目录会被拒绝，备份相关测试会以 `mkdir D:\Temp\...: Access is denied` 失败。这不是代码缺陷；`script/env.ps1` 已把 `TEMP`/`TMP` 指到 `.tools/tmp`。裸跑 `go test` 而不经过脚本时，先自己设这两个变量。

## C 编译器与 -race

本机有 gcc 16.2.0（w64devkit 2.11.0，`D:\DEVtools\w64devkit\w64devkit\bin`，不在 PATH）。跑 `-race` 需要：

```powershell
$env:PATH = 'D:\DEVtools\w64devkit\w64devkit\bin;' + $env:PATH
$env:CGO_ENABLED = '1'
script/go.ps1 test -race ./internal/store
```

只出 Linux 产物时用 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`。

## Git 与推送

- 仓库必须是 **SHA-1** 对象格式（`git rev-parse --show-object-format` 返回 `sha1`）。SHA-256 仓库能正常 push，但 GitHub 托管 runner 的 git 是 SHA-1 客户端，checkout 会报 `mismatched algorithms: client sha1; server sha256`，整条 CI 静默失效。
- 本机 git 走 schannel 取不到凭据；`credential.helper = !gh auth git-credential` 会让 Git for Windows 的 `sh` 建不出信号管道。
- 推送用 `script/push.ps1 <ref>`：它手动向 `gh auth git-credential get` 取一次凭据、拼进 URL 推送，再刷新远端跟踪引用。删除远端引用用 `script/push.ps1 -Delete <ref>`。

## 容器

本机没有 Docker，镜像只由 GitHub Actions 在 `v*` tag 上构建并推送到 GHCR。本地能验证的是脚本逻辑：`script/update_sh_test.sh` 用假 docker/curl 跑遍 `deploy/update.sh` 的成功、拉取失败、启动失败、首次部署、同镜像与 VERSION 展开，CI 也会跑它。