# AGENTS.md

## 开发环境与本地检查

本机工具路径、临时目录限制、`-race` 与推送方式见 `docs/agents/dev-env.md`。

- Go 命令：Windows 用 `script/go.ps1 <子命令>`、提交前 `script/check.ps1`；Linux/WSL 主机没有 `pwsh`，直接用 `go`、`gofmt`，提交前用 `script/check.sh`（两者都是 gofmt + go vet + go test，与 CI 同一组命令）。
- 推送用 `script/push.ps1 <ref>`。

## Agent skills

### Issue tracker

本仓库的 issues 和 specs 存放在 `huiyeo/yao-hot` 的 GitHub Issues 中，通过 `gh` CLI 操作。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用默认的五个状态标签（`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`）。详见 `docs/agents/triage-labels.md`。

### Domain docs

单上下文布局（根目录 `GLOSSARY.md` 加 `docs/adr/`）。详见 `docs/agents/domain.md`。
