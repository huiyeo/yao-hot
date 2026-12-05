# yao-hot 部署与运维手册（`hot.524070.xyz`）

本手册面向单台 2 核 / 2.4GB 内存 / 29GB 磁盘的 Ubuntu x86_64 服务器。

遵循 **ADR-0003**：部署机不执行 `go build`，也不执行 `docker build`；镜像由 GitHub Actions 构建并推送到 GHCR，部署机只负责拉取镜像与运行容器。运行方式见 **ADR-0008**，备份见 **ADR-0006**。

---

## 1. 宿主机准备

### 1.1 安装 Docker（官方 apt 仓库）

```bash
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc
echo \
  "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu \
  $(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}") stable" \
  | sudo tee /etc/apt/sources.list.d/docker.list > /dev/null
sudo apt-get update
sudo apt-get install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin
sudo systemctl enable --now docker
```

`unattended-upgrades` 会自动跟进同一仓库的安全更新。

### 1.2 目录与权限

容器以 uid 65532（distroless 的 `nonroot`）运行，数据目录必须属于这个 uid。

```bash
sudo mkdir -p /opt/yao-hot /var/lib/yao-hot /etc/yao-hot /var/log/caddy
sudo chown -R 65532:65532 /var/lib/yao-hot
sudo chmod 0750 /var/lib/yao-hot /etc/yao-hot
```

### 1.3 环境变量文件

```bash
sudo cp deploy/yao-hot.env.example /etc/yao-hot/yao-hot.env
sudo chown root:root /etc/yao-hot/yao-hot.env
sudo chmod 0640 /etc/yao-hot/yao-hot.env
sudo nano /etc/yao-hot/yao-hot.env
```

必填项：

- `YAO_HOT_ADMIN_PASSWORD`：站主登录密码
- `YAO_HOT_OWNER_PATH`：站主入口地址。登录页只出现在 `https://hot.524070.xyz/<该值>`，访客访问 `/admin` 等后台网址一律得到 404。只允许小写字母、数字与连字符，长度不少于 16 位（如 `openssl rand -hex 12` 的输出）。这个值要自行保存，不要写进任何公开渠道。
- `YAO_HOT_SESSION_SECRET`：使用 `openssl rand -hex 32` 生成。模板里的 `replace-with-openssl-rand-hex-32` 会让服务在启动时直接报错；留空则每次启动随机生成，重启后站主会话失效。
- `YAO_HOT_PUBLIC_BASE_URL=https://hot.524070.xyz`
- `YAO_HOT_COOKIE_SECURE=true`
- Cloudflare R2 备份凭据（`YAO_HOT_R2_*`）

`YAO_HOT_ADDR` 保持 `0.0.0.0:8080`：容器内监听全部地址，compose 只把端口发布到宿主机 `127.0.0.1:8080`，公网流量一律经过 Caddy。

### 1.4 放置 compose 文件与升级脚本

```bash
sudo cp deploy/docker-compose.yml /opt/yao-hot/docker-compose.yml
sudo cp deploy/update.sh /opt/yao-hot/update.sh
sudo chmod 0755 /opt/yao-hot/update.sh
```

### 1.5 Caddy 反向代理

将 `deploy/Caddyfile` 中的 `hot.524070.xyz` 站点配置加入 `/etc/caddy/Caddyfile`，校验并重载：

```bash
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

Caddy 留在宿主机，反代到 `127.0.0.1:8080`，并用 `health_uri /healthz` 每 30 秒探测一次。

## 2. 首次部署

```bash
sudo /opt/yao-hot/update.sh
```

脚本把要使用的镜像写进 `/opt/yao-hot/.env`，拉取镜像、重建容器，并在 30 秒内轮询 `http://127.0.0.1:8080/healthz`。拉取、启动或探测任一步失败都会走同一套回退：首次运行没有可回退的镜像时，脚本会停掉失败的容器再退出，不会把未通过探测的容器留在后台重试。

容器内只有 `/yao-hot` 一个可执行文件，根文件系统只读，唯一的可写路径是挂载进容器的 `/var/lib/yao-hot`。

## 3. 首次启动初始化核对

1. 全新空库首次启动时，程序会自动幂等导入 4 个默认关注领域及种子信源：
   - **AI**（`ai`，逐条评分，门槛 60 / 65 / 76，默认私密）
   - **财经**（`finance`，逐条评分，门槛 60 / 65 / 76，默认私密）
   - **国际新闻**（`world`，热度驱动，48h ≥ 3 独立信源，门槛 55 / 60 / 68，默认私密）
   - **中国新闻**（`china`，热度驱动，48h ≥ 3 独立信源，门槛 55 / 60 / 68，覆盖官方口径 + 海外视角，默认私密）
2. 访问 `https://hot.524070.xyz/<YAO_HOT_OWNER_PATH 的值>`，用站主密码登录。
3. 在后台「模型与预算」中配置各步骤模型，并核对月度预算上限（默认 `¥20`）。各服务商的 Base URL、模型名、思考模式与价目见第 4 节「模型网关配置」。
4. 在后台「信源管理」中逐一点击「试抓」验证各初始种子信源的连通性与解析结果，按需启停或增删。
5. 确认内容质量满意后，再在「关注领域」中将希望对外公开的领域可见性从「私密」切换为「公开」。

> 注意：后续重启服务绝不会覆盖站主对关注领域或信源的任何修改，也不会重新导入已删除的默认领域。

## 4. 模型网关配置

后台「模型与预算」按处理步骤分别配置 OpenAI 兼容接口：预筛（prescreen）、评分（score）、中文写作（write）、向量嵌入（embedding）、事件归组（event_group）、事件复核（event_review）、全文翻译（translate）。每个步骤可以指向不同服务商。

程序把请求发到 `Base URL` 加 `/chat/completions`（对话）或加 `/embeddings`（向量）。Base URL 填服务商给出的 API 前缀（有的含 `/v1`，有的就是域名根地址），末尾不要带这两个具体路径。

### 4.1 DeepSeek（预筛、评分、写作、事件归组、事件复核）

- Base URL：`https://api.deepseek.com`（根地址，不追加 `/v1`）
- 模型：`deepseek-flash`（对应 DeepSeek-V4.1-Flash，默认使用）；`deepseek-v4-pro`（对应 DeepSeek-V4-Pro，能力更强、价格更高）
- 预筛、评分、写作、事件归组、事件复核五个步骤分别填入上面的 Base URL、模型名与 API Key。

#### 思考模式

DeepSeek 模型默认开启思考模式，并在输出最终回答前先输出一段思维链内容，用于提升答案的准确性；思考强度默认 `high`。

- 开启用请求体的 `{"thinking": {"type": "enabled"}}`，关闭用 `{"thinking": {"type": "disabled"}}`；强度用 `reasoning_effort`（可选 `low`、`high`、`max`）。
- 在 OpenAI SDK 的 Chat Completion 中，`thinking` 需要放进 `extra_body`：

```python
client.chat.completions.create(
    model="deepseek-flash",
    messages=messages,
    reasoning_effort="high",
    extra_body={"thinking": {"type": "enabled"}},  # 关闭改为 {"thinking": {"type": "disabled"}}
)
```

- 思考模式下 `temperature`、`presence_penalty`、`frequency_penalty` 不生效：传入不会报错，但会被忽略。
- 后台「模型与预算」为每个步骤提供「开启思考模式」勾选与「思考强度」下拉（`low`/`high`/`max`，留空用服务端默认）。预筛、评分、事件归组、事件复核、翻译默认关闭思考（发送 `{"thinking": {"type": "disabled"}}`），中文写作默认开启且强度 `high`。
- `thinking` 与 `reasoning_effort` 只在 Base URL 为 `api.deepseek.com` 的端点发送；其它兼容端点自动省略，避免被当作未知参数拒绝。每次请求同时发送 `max_tokens`（默认 8192）以避免 JSON 输出被截断。

#### 价目（人民币，每百万 tokens）

| 模型 | 计费项 | 空闲时段 | 高峰时段 |
|---|---|---|---|
| deepseek-flash | 输入（缓存命中） | 0.02 元 | 0.04 元 |
| deepseek-flash | 输入（缓存未命中） | 1 元 | 2 元 |
| deepseek-flash | 输出 | 4 元 | 8 元 |
| deepseek-v4-pro | 输入（缓存命中） | 0.15 元 | 0.30 元 |
| deepseek-v4-pro | 输入（缓存未命中） | 4.5 元 | 9 元 |
| deepseek-v4-pro | 输出 | 13.5 元 | 27 元 |

计费时段：空闲时段价格是高峰时段价格的一半。北京时间周一至周五（不含中国法定节假日）9:00 - 12:00、14:00 - 18:00 为高峰时段；其余时段，包括周末与中国法定节假日全天，均为空闲时段。

> 后台「模型与预算」的单价与月度预算全部以人民币（元）计，默认月度上限 `¥20`。DeepSeek 分时模型勾选「分时计价」后，按高峰、空闲两组分别填入「输入-缓存命中」「输入-缓存未命中」「输出」六个单价（每百万 tokens，单位元）；非分时模型只用高峰一组价格、不受时段影响。分时判定按请求完成时刻的北京时间：周一至周五 9:00 - 12:00、14:00 - 18:00 为高峰，周末与中国法定节假日全天为空闲。法定节假日数据以 `internal/holiday/data/<年份>.json` 随年份维护并内嵌，当年数据缺失时服务启动失败并提示需补充的年份。

### 4.2 硅基流动 SiliconFlow（向量嵌入、全文翻译）

- Base URL：`https://api.siliconflow.cn/v1`
- 向量嵌入（embedding）：模型 `BAAI/bge-m3`，免费，1024 维度，单条最大 8192 tokens，支持多语言与长文档。
- 全文翻译（translate）：模型 `tencent/Hunyuan-MT-7B`（免费），与嵌入共用同一个 Base URL。
- 两个步骤分别填入该 Base URL、对应模型名与 API Key；单价填 `0`。

官方依据：

- DeepSeek 模型与价格：<https://api-docs.deepseek.com/zh-cn/quick_start/pricing>
- DeepSeek 思考模式：<https://api-docs.deepseek.com/zh-cn/guides/thinking_mode>
- SiliconFlow BAAI/bge-m3：<https://www.siliconflow.cn/models/BAAI%2Fbge-m3>
- SiliconFlow tencent/Hunyuan-MT-7B：<https://www.siliconflow.cn/models/tencent%2FHunyuan-MT-7B>

## 5. 日常升级与回滚

1. 推送版本 tag（例如 `git tag v1.0.1 && git push origin v1.0.1`）。
2. 等待 GitHub Actions 的 `CI & Off-Host Release` 工作流通过全量测试，并把 `ghcr.io/huiyeo/yao-hot:v1.0.1` 与 `:latest` 推送到 GHCR。
3. 在部署机执行：

```bash
sudo VERSION=v1.0.1 /opt/yao-hot/update.sh
```

回滚就是把版本换回上一个 tag：

```bash
sudo VERSION=v1.0.0 /opt/yao-hot/update.sh
```

从 `/admin/login` 作为入口的版本升级到使用站主入口的版本之前，先在 `/etc/yao-hot/yao-hot.env` 里加入 `YAO_HOT_OWNER_PATH`。缺少这个变量时新版本启动即报错退出，`update.sh` 会在健康探测失败后回退到上一个版本。

当前正在运行的镜像记录在两处：`/opt/yao-hot/.env` 里的 `YAO_HOT_IMAGE`，以及 `/var/lib/yao-hot/deployed-image`。后者记录的是 `repo@sha256:...` 形式的镜像 digest，而不是 tag，因为 `:latest` 之类的 tag 会被重新构建覆盖，记 tag 无法把钱退到与当前不同的构建。脚本在拉取、启动或健康探测任一步失败时都会按记录回退，回退前先拉取该镜像，回退完成后同样探测健康并打印结果。

## 6. Cloudflare R2 备份恢复演练（ADR-0006）

每日凌晨 03:00（Asia/Shanghai）`yao-hot` 通过 SQLite `VACUUM INTO` 生成一致性在线快照，gzip 压缩后上传至 R2（默认路径 `<prefix>/yao-hot-YYYYMMDD-HHMMSS.db.gz`，保留 30 天）。快照的临时文件写在 `TMPDIR`（指向数据卷）里，不占用容器内存。

### 6.1 配置项与启用验证

`/etc/yao-hot/yao-hot.env` 中的四项凭据必须全部非空，缺任意一项每日备份都不会启用：

- `YAO_HOT_R2_ENDPOINT`：`https://<account_id>.r2.cloudflarestorage.com`
- `YAO_HOT_R2_BUCKET`：存储桶名称
- `YAO_HOT_R2_ACCESS_KEY_ID`：R2 Access Key ID
- `YAO_HOT_R2_SECRET_ACCESS_KEY`：R2 Secret Access Key

可选：`YAO_HOT_R2_KEY_PREFIX`（默认 `yao-hot`）、`YAO_HOT_BACKUP_RETENTION_DAYS`（默认 30），示例见 `deploy/yao-hot.env.example` 的 R2 段。

验证方式：

1. 凭据齐全时启动服务，日志不再出现 `警告：R2 每日备份未启用` 一行。
2. 打开「站主后台 → 内容诊断」页：顶部备份卡片显示「R2 每日备份已启用」，并列出保留天数、最近一次备份时间与大小、下一次计划时间。
3. 在「运行记录与维护任务」页手动点击「R2 备份」，返回成功且记录出现在诊断页「最近一次」。
4. 凭据为空时启动服务，日志出现明确的未启用警告，诊断页显示「备份未启用」并列出缺少的配置项；每日 03:00 会写入一条 `skipped` 状态的运行记录（含跳过原因与时间），不会产生空的成功记录。
5. 也可在部署主机查询运行记录：`sudo sqlite3 -readonly /var/lib/yao-hot/yao-hot.db "SELECT job_type,status,detail,started_at FROM job_run_logs WHERE job_type='r2_backup' ORDER BY id DESC LIMIT 5;"`。执行 `deploy/update.sh` 时若凭据为空会打印补齐提示。

### 6.2 下载最近快照并校验完整性

```bash
mkdir -p /tmp/yao-hot-restore
aws s3 ls "s3://${YAO_HOT_R2_BUCKET}/yao-hot/" \
  --endpoint-url "${YAO_HOT_R2_ENDPOINT}"

aws s3 cp "s3://${YAO_HOT_R2_BUCKET}/yao-hot/yao-hot-20261203-030000.db.gz" \
  /tmp/yao-hot-restore/backup.db.gz \
  --endpoint-url "${YAO_HOT_R2_ENDPOINT}"

gunzip -c /tmp/yao-hot-restore/backup.db.gz > /tmp/yao-hot-restore/yao-hot.db
sqlite3 /tmp/yao-hot-restore/yao-hot.db "PRAGMA integrity_check;"
# 期望输出: ok
```

### 6.3 正式回滚恢复到生产路径

```bash
# 1. 停止容器，避免写入冲突
cd /opt/yao-hot && sudo docker compose stop

# 2. 留存当前损坏/旧库副本以便排查
sudo mv /var/lib/yao-hot/yao-hot.db /var/lib/yao-hot/yao-hot.db.before-restore.$(date +%s) || true
sudo rm -f /var/lib/yao-hot/yao-hot.db-wal /var/lib/yao-hot/yao-hot.db-shm

# 3. 放入恢复后的数据库并修正属主（容器以 uid 65532 写入）
sudo cp /tmp/yao-hot-restore/yao-hot.db /var/lib/yao-hot/yao-hot.db
sudo chown 65532:65532 /var/lib/yao-hot/yao-hot.db
sudo chmod 0640 /var/lib/yao-hot/yao-hot.db

# 4. 启动容器并验证健康检查与数据
cd /opt/yao-hot && sudo docker compose up -d
curl -fsS http://127.0.0.1:8080/healthz
sudo docker compose ps

# 5. 清理临时目录
rm -rf /tmp/yao-hot-restore
```

## 7. 巡检

```bash
# 内存与 CPU（对照 ADR-0003：常驻 <= 400MB，峰值 <= 700MB）
sudo docker stats --no-stream yao-hot

# 容器日志（json-file 驱动，单文件 10MB，保留 3 个）
sudo docker logs --tail 100 yao-hot

# 容器状态与重启原因
cd /opt/yao-hot && sudo docker compose ps
sudo docker inspect --format '{{.State.Status}} {{.RestartCount}}' yao-hot
```

`mem_reservation: 400m` 与 `mem_limit: 700m` 在 compose 文件里，改预算时改那两行再 `docker compose up -d`。`GOMEMLIMIT=350MiB` 保留在同一份文件的 `environment` 里。

宿主机自身的守护进程占用（`dockerd`、`containerd`）不在 yao-hot 的 700MB 预算内，用下面的命令单独看：

```bash
ps -o rss= -C dockerd,containerd | awk '{s+=$1} END {print s/1024 " MB"}'
```

## 8. 端口约定与新增服务

Caddy 只反代到宿主机 `127.0.0.1`。yao-hot 占用 `8080`，后续服务从 `8081` 开始往上分配，每个服务在自己的仓库里带一份 compose 文件、发布到自己那段端口，再在 `/etc/caddy` 里加一段站点配置并 `systemctl reload caddy`。

新增服务不改动 `/opt/yao-hot` 下的任何文件。
