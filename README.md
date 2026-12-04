# yao-hot

个人多领域信息聚合平台：采集资料、模型预筛与评分、中文精选、生成日报。单进程、单 SQLite 文件、服务端直出 HTML，没有前端构建步骤。

线上实例：https://hot.524070.xyz

## 能力

- **关注领域**：两种精选模式。`per_item` 逐条预筛、双次盲评；`heat_driven` 靠跨信源的事件热度驱动，交付 `heat_min_sources` 个信源共同报道的事件。
- **模型网关**：预筛、评分、写作、事件归组、翻译各用独立模型配置；按月预算熔断，触顶后继续采集、暂停一切付费处理，下月自动恢复。
- **事件归组与热度**：全站共享事件图谱，同一次报道去重、同故事进展保留，按热度排行。
- **日报**：北京时间 08:00 按规则生成，站主与访客分栏，可见性隔离。
- **阅读体验**：资料详情页、按需全文翻译、FTS5 全文搜索、深浅色外观。
- **生命周期**：采集 72 小时仍未处理的资料成为过期资料（保留标题，不再进入模型处理）；30 天未入选的正文清空并从全文索引移除；每日 R2 在线备份。
- **后台**：人工修正与防覆盖锁、模型与预算配置、定时任务运行记录与手动触发。

## 架构

单进程 Go 服务，SQLite 存全部状态，模板渲染页面；部署为宿主机 Caddy 反代到容器 `127.0.0.1:8080`。

```text
cmd/yao-hot/          进程入口
internal/
├── app/              装配、调度、端到端测试
├── store/            SQLite：资料 / 关注领域 / 选择 / 事件 / 维护任务
├── pipeline/         per_item 与 heat_driven 两条处理路径
├── llm/              模型网关
├── ingest/           RSS 与外部推送采集
├── vector/           向量召回
├── web/              页面模板、JSON 接口、搜索、限流
├── backup/           R2 每日在线备份
├── auth/             站主登录
├── clock/            可控时钟（测试用）
└── domain/           领域类型与规则
deploy/               docker-compose.yml · update.sh · Caddyfile
docs/                 ADR、部署步骤、agent 指引
```

依赖只有 `modernc.org/sqlite`（纯 Go 实现，因此 `CGO_ENABLED=0` 也能构建），其余是标准库。

## 本地运行

需要 Go 1.26。Windows 上用 `script/go.ps1` 免去手设环境变量。

```powershell
$env:YAO_HOT_ADMIN_PASSWORD = 'dev-password'
script/go.ps1 run ./cmd/yao-hot
```

默认监听 `:8080`，数据库落在 `data/yao-hot.db`（首次启动会写入四个领域的初始配置）。打开 `http://127.0.0.1:8080/admin`，用上面那个密码登录。

没配置模型时，采集和浏览照常，模型处理会停；模型在 `/admin` 的「模型与预算」里配置，API key 存在 SQLite 里，改配置不用重启。完整的环境变量见 `deploy/yao-hot.env.example`。

## 测试与检查

```powershell
script/check.ps1        # gofmt + go vet + go test
script/check.ps1 -Quick # 只跑前两项
```

CI 另外跑 `shellcheck`、`actionlint`，以及 `deploy/update.sh` 的控制流测试（`script/update_sh_test.sh`，用假 docker/curl 覆盖回滚路径）。

## 部署

镜像由 GitHub Actions 在 `v*` tag 上构建并推送到 GHCR，部署机只拉取。步骤见 [`docs/deploy.md`](docs/deploy.md)，架构决定见 [`docs/adr/0008-containerize-app-services.md`](docs/adr/0008-containerize-app-services.md)。

## 文档

- [`GLOSSARY.md`](GLOSSARY.md) —— 领域词汇（资料、关注领域、精选、过期资料……）
- [`docs/adr/`](docs/adr/) —— 架构决定记录
- [`docs/deploy.md`](docs/deploy.md) —— 部署与运维
- [`docs/agents/`](docs/agents/) —— 给 agent 的约定：issue 流程、triage 标签、领域文档、本机开发环境