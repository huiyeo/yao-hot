# 开发环境事实

Windows 11 开发机（以及 Linux/WSL 主机，见「Go」一节的平台说明）上会让 agent 走弯路的几条事实。凡是能被脚本固定的，都已经固定在 `script/` 里；这里只记录脚本替你决定的原因，以及查不到的坑。

## Go

- 工具链在 `D:\DEVtools\go-toolchain\go\bin\go.exe`（go1.27.1），不在 PATH。
- `%LOCALAPPDATA%\go-build` 与 `%USERPROFILE%\go\pkg\mod` 不可写；所有缓存固定在仓库内 `.tools/`（已 gitignore）。
- 直接用 `script/go.ps1 <go 子命令>`，它设好 `GOCACHE`、`GOMODCACHE`、`GOPATH`、`GOTMPDIR`、`TEMP`、`TMP`。
- 提交前跑 `script/check.ps1`（gofmt + go vet + go test），与 CI 同一组命令。
- Linux/WSL 主机没有 `pwsh`：直接使用 `go`、`gofmt` 与 `script/check.sh`（gofmt + go vet + shellcheck（已安装时）+ `bash script/update_sh_test.sh` + go test，覆盖 CI 的本地可跑部分；`actionlint` 仅 CI 跑）；`script/check.sh` 自行把 `GOCACHE`、`TEMP`、`TMP` 指到仓库内 `.tools/`，裸跑 `go` 命令时自行设置同样的变量；`script/env.ps1` 里的 `GOCACHE`、`GOMODCACHE` 等只对 Windows 有效。

## 真实模型核对

- 密钥只放仓库外的 `/root/.config/yao-hot/live.env`（权限 600），内容为 `ZHIPU_API_KEY=...` 与 `SILICONFLOW_API_KEY=...`；需要 Groq 时再加 `GROQ_API_KEY=...`。不要写进命令参数、文档或仓库。
- 加载：`set -a; . /root/.config/yao-hot/live.env; set +a`，再执行 `go test -tags live ./internal/llm -run TestLiveFreeModelGateway -v`（Windows 用 `script/go.ps1 test -tags live ...`）。
- 测试在缺少密钥时自动跳过；429 与 5xx 按 10 秒起、最长 60 秒退避重试。`GROQ_API_KEY` 存在时还会跑短输入降级检查。
- 该测试只读真实接口、不写仓库；`internal/testkit` 的本地 mock 环境不能替代它。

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
- 本地启用钩子一次：`git config core.hooksPath .githooks`；`.githooks/pre-push` 会跑 `script/check.sh`，失败即拒绝推送，紧急时可 `git push --no-verify`。

## 容器

本机没有 Docker，镜像只由 GitHub Actions 在 `v*` tag 上构建并推送到 GHCR。本地能验证的是脚本逻辑：`script/update_sh_test.sh` 用假 docker/curl 跑遍 `deploy/update.sh` 的成功、拉取失败、启动失败、首次部署、同镜像与 VERSION 展开，CI 也会跑它。

## 线上核实

issues 里的「线上」状态可在部署主机上只读核对：

- 部署主机：在会话中用 `ssh_list` 查看 SSH 别名；仓库检出在 `~/yao-hot`。
- 应用以 UID 65532 运行，数据在 `/var/lib/yao-hot/yao-hot.db`。只读查询：`sudo sqlite3 -readonly /var/lib/yao-hot/yao-hot.db "<SQL>"`。
- 配置在 `/etc/yao-hot/yao-hot.env`（含密钥，只取需要的键，勿贴密钥）。
- 常用表：`sources`（信源与 `last_error`、`last_collected_at`、`last_inserted_count`）、`model_configs`（模型步骤与价格）、`model_usage_logs`（用量与成本）、`job_run_logs`（采集与流水线运行记录）。
- `sources.last_error` 是上次采集的快照。判断站点是否可用时，用采集器实际抓取或 `PreviewSource` 复测，普通 curl 的结果不能作为判据。
- 单源复测用 `go run ./cmd/yao-hot preview --kind rss|web_list|json --url <地址> [--selector <list_selector>] [--content-selector <selector>] [--use-jina]`；它调用 `PreviewSource`，只读、不落库、不需要管理员口令。
