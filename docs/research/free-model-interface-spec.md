# 免费模型接口规格与接入方案

> 访问与核对日期：2026-12-05。接口事实取自各厂商官方文档，来源链接见文末。本文只描述接口与改动点，不含任何真实 API key。

## 一、已确定的决策

| 决策 | 内容 |
|---|---|
| 预筛、盲评打分、中文写作、事件归组、事件复核、全文翻译 | 统一使用智谱 `glm-4.7-flash` |
| 向量召回 | 沿用硅基流动 `BAAI/bge-m3`，不重建索引 |
| 备选通道 | 人工在后台切换；代码不做自动故障转移 |
| 备选模型 | 硅基流动 `THUDM/GLM-Z1-9B-0414`；Groq `openai/gpt-oss-120b` 仅作短输入极端降级 |
| 智谱 `response_format` | 按端点适配，对智谱省略，只靠提示词约束 JSON |
| 智谱思考模式 | 预筛、评分、归组、复核、翻译关闭；中文写作保持默认开启 |
| 免费步骤与预算熔断 | 标记 `FreeModel` 的步骤跳过熔断检查 |
| API key | 由站主在 `/admin` 的「模型与预算」逐步骤填入，本文只写占位符 |

## 二、网关现有的请求与响应契约

- 端点拼接：`buildCompletionsEndpoint` 去掉 base URL 末尾斜杠后追加 `/chat/completions`（`internal/llm/gateway.go:751`）；`buildEmbeddingsEndpoint` 同理追加 `/embeddings`（`:759`）。
- 鉴权：`Authorization: Bearer <APIKey>`，`Content-Type: application/json`。
- 请求字段：`model`、`messages`、`temperature`、`response_format`、`max_tokens`；仅在 DeepSeek 端点附加 `thinking` / `reasoning_effort`（`buildChatRequest`，`:96`）。
- 响应解析：`choices[0].message.content` 取文本；`usage.prompt_tokens`、`usage.completion_tokens`，缓存命中兼容 `prompt_cache_hit_tokens` 与 `prompt_tokens_details.cached_tokens`（`chatUsage`，`:143`）。
- 失败处理：429 与 5xx 做 2 次指数退避重试（`doChatWithRetry`）；其它非 2xx 直接返回错误。
- 预算：`invokePaidChat` 在 `budget.Tripped` 时返回 `ErrBudgetTripped`（`:619`）。

## 三、逐模型接口规格

### 1. 智谱 GLM-4.7-Flash（主模型）

| 项目 | 值 |
|---|---|
| 接入 base URL | `https://open.bigmodel.cn/api/paas/v4/` |
| 对话完整地址 | `POST https://open.bigmodel.cn/api/paas/v4/chat/completions` |
| 模型代码 | `glm-4.7-flash`（官方枚举为小写，后台不要填展示名 `GLM-4.7-Flash`） |
| 鉴权 | `Authorization: Bearer <APIKey>` |
| 上下文窗口 | 200K token |
| 单次最大输出 | 128K token；`max_tokens` 字段上限 131072 |
| 价格 | 输入、输出、缓存命中均标「免费」 |
| 思考模式 | GLM-4.7 系列默认开启；请求体 `thinking.type` 取 `enabled` / `disabled` |
| `response_format` | 接口字段说明写「仅 GLM-5.3 系列及以上支持」，模型页与结构化输出页却写支持 JSON；本方案对智谱省略该字段 |
| 限速 | 官方只说明按账户权益设并发上限，具体 RPM/TPM 未公开；2026-12-05 实测免费档高峰期频繁返回 429 code 1305「该模型当前访问量过大」，短时间重试可通过 |

网关对智谱实际发送的请求体（以盲评打分为例）：

```json
{
  "model": "glm-4.7-flash",
  "messages": [
    {"role": "system", "content": "..."},
    {"role": "user", "content": "..."}
  ],
  "temperature": 0.2,
  "max_tokens": 8192,
  "thinking": {"type": "disabled"}
}
```

中文写作步骤去掉 `thinking` 字段，保留服务端默认开启。响应示例：

```json
{
  "id": "...",
  "model": "glm-4.7-flash",
  "choices": [{"message": {"role": "assistant", "content": "{\"score\": 80, \"reason\": \"...\"}", "reasoning_content": ""}}],
  "usage": {
    "prompt_tokens": 1234,
    "completion_tokens": 256,
    "total_tokens": 1490,
    "prompt_tokens_details": {"cached_tokens": 0}
  }
}
```

官方文档的 `usage` 用 `prompt_tokens_details.cached_tokens`，与网关 `chatUsage` 已兼容；响应里的 `reasoning_content` 网关不读取，不会混入正文。

### 2. 硅基流动 BAAI/bge-m3（向量召回，保持不变）

| 项目 | 值 |
|---|---|
| 接入 base URL | `https://api.siliconflow.cn/v1` |
| 向量完整地址 | `POST https://api.siliconflow.cn/v1/embeddings` |
| 模型代码 | `BAAI/bge-m3` |
| 鉴权 | `Authorization: Bearer <APIKey>` |
| 价格 | 免费 |

请求体只含 `model` 与 `input`；响应取 `data[0].embedding`。当前向量索引按该模型的维度建立，保持模型不变即无需重建。

### 3. 硅基流动 THUDM/GLM-Z1-9B-0414（首选备选）

| 项目 | 值 |
|---|---|
| 接入 base URL | `https://api.siliconflow.cn/v1` |
| 对话完整地址 | `POST https://api.siliconflow.cn/v1/chat/completions` |
| 模型代码 | `THUDM/GLM-Z1-9B-0414` |
| 上下文窗口 | 131,072 token |
| 最大输出 | 模型页标注「暂未提供」，未确认；需实测 8192 |
| JSON 模式 | 模型页标注支持，可发送 `response_format={"type":"json_object"}` |
| 价格 | 免费 |

2026-12-05 实测：该模型为推理模型，在 `max_tokens` 8192 下盲评打分、事件归组、全文翻译多次只返回推理内容或空 `content`，导致 JSON 解析失败；预筛、中文写作、事件复核可用。作为备选时只适合短输出步骤，或需要把生成上限提高到推理预算之外。

### 4. Groq openai/gpt-oss-120b（短输入极端降级）

| 项目 | 值 |
|---|---|
| 接入 base URL | `https://api.groq.com/openai/v1` |
| 对话完整地址 | `POST https://api.groq.com/openai/v1/chat/completions` |
| 模型代码 | `openai/gpt-oss-120b` |
| 上下文窗口 | 131,072 token |
| 最大输出 | 65,536 token |
| 免费档限额 | 30 RPM、1,000 RPD、8,000 TPM、200,000 TPD |
| 生成上限字段 | 官方已把 `max_tokens` 标记弃用，建议 `max_completion_tokens` |
| JSON 模式 | `json_object` 与 `json_schema` 都支持，`strict` 可用 |

网关对 Groq 实际发送的请求体（以预筛为例）：

```json
{
  "model": "openai/gpt-oss-120b",
  "messages": [{"role": "system", "content": "..."}, {"role": "user", "content": "..."}],
  "temperature": 0.0,
  "max_completion_tokens": 3000,
  "response_format": {"type": "json_object"}
}
```

免费档 TPM 8,000 是输入与输出的合计。正文上限 12,000 字符，单是输入就可能接近或超过 8,000 token，因此 Groq 只能承接不含长正文的极短调用，作为极端降级，实际备选优先用 `GLM-Z1-9B-0414`。

### 5. 本次退出的模型

| 模型 | 退出原因 |
|---|---|
| 硅基流动 `tencent/Hunyuan-MT-7B` | 7B 纯翻译模型，32K 上下文，官方只标「JSON 模式支持」，无 `translated_body` 示例；默认输出纯译文，JSON 契约未确认。保留作翻译质量对照。 |
| Cloudflare `@cf/meta/llama-3.1-8b-instruct` | 官方 2026-05-30 起弃用，详情页已不可用，上下文与最大输出无法确认。 |

## 四、每一步的配置

| 步骤 | BaseURL | Model | FreeModel | thinking | response_format | 生成上限 | temperature |
|---|---|---|---|---|---|---|---|
| 预筛 | `https://open.bigmodel.cn/api/paas/v4/` | `glm-4.7-flash` | 是 | disabled | 省略 | `max_tokens` 8192 | 0.0 |
| 盲评打分 | `https://open.bigmodel.cn/api/paas/v4/` | `glm-4.7-flash` | 是 | disabled | 省略 | `max_tokens` 8192 | 0.2 |
| 中文写作 | `https://open.bigmodel.cn/api/paas/v4/` | `glm-4.7-flash` | 是 | 默认开启 | 省略 | `max_tokens` 8192 | 0.2 |
| 事件归组 | `https://open.bigmodel.cn/api/paas/v4/` | `glm-4.7-flash` | 是 | disabled | 省略 | `max_tokens` 8192 | 0.0 |
| 事件复核 | `https://open.bigmodel.cn/api/paas/v4/` | `glm-4.7-flash` | 是 | disabled | 省略 | `max_tokens` 8192 | 0.0 |
| 全文翻译 | `https://open.bigmodel.cn/api/paas/v4/` | `glm-4.7-flash` | 是 | disabled | 省略 | `max_tokens` 8192 | 0.1 |
| 免费向量 | `https://api.siliconflow.cn/v1` | `BAAI/bge-m3` | 不适用 | 不适用 | 不适用 | 不适用 | 不适用 |

备选配置（人工切换时整组替换）：

| 步骤 | BaseURL | Model | FreeModel | response_format | 生成上限 |
|---|---|---|---|---|---|
| 任一 chat 步骤 | `https://api.siliconflow.cn/v1` | `THUDM/GLM-Z1-9B-0414` | 是 | `json_object` | `max_tokens` 8192 |
| 极短输入步骤 | `https://api.groq.com/openai/v1` | `openai/gpt-oss-120b` | 是 | `json_object` | `max_completion_tokens` 3000 |

## 五、需要改动的代码点

| 文件与位置 | 改动 | 原因 |
|---|---|---|
| `internal/llm/gateway.go:67` `endpointHost` 与 `isDeepSeekEndpoint` 旁 | 新增 `isZhipuEndpoint`（host 为 `open.bigmodel.cn`）与 `isGroqEndpoint`（host 为 `api.groq.com`） | 按端点区分请求字段 |
| `internal/llm/gateway.go:43` `chatCompletionRequest` | 增加 `MaxCompletionTokens int` 字段，JSON tag `max_completion_tokens,omitempty` | Groq 使用新字段 |
| `internal/llm/gateway.go:96` `buildChatRequest` | 智谱端点把 `ResponseFormat` 置空；智谱端点按 `cfg.ThinkingEnabled` 决定是否发送 `thinking`（关闭发 `{"type":"disabled"}`，开启不发）；Groq 端点发 `max_completion_tokens=3000` 且 `MaxTokens` 置 0 | 解决 response_format 冲突、思考模式、Groq 弃用字段 |
| `internal/llm/gateway.go:619` `invokePaidChat` | `cfg.FreeModel` 为真时跳过 `budget.Tripped` 检查 | 免费步骤不因历史付费花费触发的熔断被拦 |
| `internal/pipeline/processor.go:192` `ProcessPending` | 熔断时记录 `BudgetTripped` 后继续，不再提前 `return` | 编排层原本在熔断时直接结束，免费步骤根本到不了网关 |
| 不需要改动 | `Embed`、`prompts.go`、各步骤的 JSON 解析 | 提示词已强制严格 JSON，解析支持 `prompt_tokens_details.cached_tokens` |

## 六、接入实测核对清单

拿到 key 后逐项实测，判据写明。密钥放仓库外 `/root/.config/yao-hot/live.env`（权限 600），按 `docs/agents/dev-env.md` 的「真实模型核对」加载后执行 `go test -tags live ./internal/llm -run TestLiveFreeModelGateway -v`。下面的 curl 只作为单项手查参考，命令中的 key 用环境变量，不写进命令参数与仓库。

### 1. 智谱基础调用与 JSON 输出

```bash
curl -sS https://open.bigmodel.cn/api/paas/v4/chat/completions \
  -H "Authorization: Bearer $ZHIPU_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"glm-4.7-flash","messages":[{"role":"user","content":"只输出 JSON 对象 {\"ok\":true}，不要额外文字"}],"temperature":0.2,"max_tokens":8192,"thinking":{"type":"disabled"}}'
```

判据：HTTP 200；`choices[0].message.content` 能解析为 JSON；`usage.prompt_tokens_details.cached_tokens` 存在。

### 2. 验证是否真的不支持 `response_format`

在上一请求体加 `"response_format":{"type":"json_object"}` 再请求一次，记录返回：若 200 且行为正常，说明接口容忍该字段；若 400 或不生效，确认省略是正确的。

### 3. 验证 8192 输出不被推理挤占

分别用 `thinking.type` 为 `disabled` 与省略 `thinking` 各发一次长正文请求，比较 `usage.completion_tokens` 与返回内容长度。判据：关闭思考时 `completion_tokens` 基本等于正文 token；开启时明显偏大，确认写作步骤单独保留开启。

### 4. 验证 12000 字符正文不超上下文且输出完整

用一条 12000 字符的正文走一次预筛提示词，判据：HTTP 200，返回的 JSON 可解析，没有出现输出截断导致的 JSON 解析失败。

### 5. 硅基流动向量

```bash
curl -sS https://api.siliconflow.cn/v1/embeddings \
  -H "Authorization: Bearer $SILICONFLOW_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"BAAI/bge-m3","input":"测试文本"}'
```

判据：`data[0].embedding` 长度与现有向量索引维度一致；向量召回结果与更换前可比。

### 6. 备选 GLM-Z1-9B-0414

把上面的智谱命令换成 `https://api.siliconflow.cn/v1/chat/completions`、模型 `THUDM/GLM-Z1-9B-0414`、带 `response_format={"type":"json_object"}`、`max_tokens` 8192。判据：HTTP 200，JSON 可解析，8192 输出不截断。

### 7. Groq 降级实测

用不含长正文的短提示词，带 `max_completion_tokens=3000` 与 `response_format={"type":"json_object"}`，判据：HTTP 200 且 JSON 可解析；再测含 12000 字符正文的请求，记录是否 429，确认其不适合长输入。

## 七、来源

- 智谱对话补全接口：https://docs.bigmodel.cn/api-reference/%E6%A8%A1%E5%9E%8B-api/%E5%AF%B9%E8%AF%9D%E8%A1%A5%E5%85%A8
- 智谱 GLM-4.7-Flash 模型页：https://docs.bigmodel.cn/cn/guide/models/free/glm-4.7-flash
- 智谱定价：https://docs.bigmodel.cn/cn/guide/start/pricing
- 智谱核心参数：https://docs.bigmodel.cn/cn/guide/start/concept-param
- 硅基流动对话补全：https://api-docs.siliconflow.cn/docs/api/chat-completions-post
- 硅基流动 Hunyuan-MT-7B：https://www.siliconflow.cn/models/tencent%2FHunyuan-MT-7B
- 硅基流动 GLM-Z1-9B-0414：https://www.siliconflow.cn/models/THUDM%2FGLM-Z1-9B-0414
- 硅基流动限速：https://docs.siliconflow.com/cn/userguide/rate-limits/rate-limit-and-upgradation
- Groq API 参考：https://console.groq.com/docs/api-reference
- Groq 限速：https://console.groq.com/docs/rate-limits
- Groq 结构化输出：https://console.groq.com/docs/structured-outputs
- Cloudflare 兼容接口：https://developers.cloudflare.com/workers-ai/configuration/open-ai-compatibility/
- Cloudflare 定价：https://developers.cloudflare.com/workers-ai/platform/pricing/