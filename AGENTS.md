# AGENTS.md

## 开发环境与本地检查

本机工具路径、临时目录限制、`-race` 与推送方式见 `docs/agents/dev-env.md`。

- Go 命令：Windows 用 `script/go.ps1 <子命令>`、提交前 `script/check.ps1`；Linux/WSL 主机没有 `pwsh`，直接用 `go`、`gofmt`，提交前用 `script/check.sh`（gofmt + go vet + shellcheck（已安装时）+ `bash script/update_sh_test.sh` + go test，覆盖 CI 的本地可跑部分；`actionlint` 仅 CI 跑）。
- 推送用 `script/push.ps1 <ref>`；Linux 上用 `git push`，并先执行一次 `git config core.hooksPath .githooks` 启用 `.githooks/pre-push` 检查。

## Agent skills

### Issue tracker

本仓库的 issues 和 specs 存放在 `huiyeo/yao-hot` 的 GitHub Issues 中，通过 `gh` CLI 操作。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用默认的五个状态标签（`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`）。详见 `docs/agents/triage-labels.md`。

### Domain docs

单上下文布局（根目录 `GLOSSARY.md` 加 `docs/adr/`）。详见 `docs/agents/domain.md`。

### Coding standards

注释与 workaround 规范（仅在编写代码或执行 `/code-review` Standards 轴前按需读取）。详见 `docs/agents/coding-standards.md`。

### Code review

审查与关单前读 `CODING_STANDARDS.md`；implement 完成后、关闭 issue 前跑一次 `/code-review`（Standards + Spec），并等该提交 CI 变绿再关单。
