# 免费模型供应商调研

> 访问日期：2026-12-05。事实全部取自官方文档、官方定价页、官方 API 文档与官方公告，每节附来源链接。官方页面未给出数字、或页面无法读取时标注「未确认」。免费政策与模型清单变动频繁，接入前请重新核对来源页面。

## 一、本项目的接入约束

以下约束来自 `internal/llm/gateway.go`、`internal/llm/prompts.go` 与 `internal/domain/pipeline.go`，它们决定哪些免费供应商可以直接接入。

- 接口形态：OpenAI 兼容的 `/chat/completions` 与 `/embeddings`，每一步独立配置 `BaseURL`、`Model`、`APIKey`。
- 请求固定带 `response_format={"type":"json_object"}` 与 `max_tokens=8192`，`temperature` 按步骤传入且非零；只有 DeepSeek 官方端点会附加 `thinking` / `reasoning_effort`，其它端点自动省略。
- 输入正文上限 12000 字符（`maxMaterialBodyRunes`），叠加提示词与 8192 输出预算，实际需要至少 32K 上下文、且单次可输出 8192 token 的模型。
- 步骤：预筛、盲评打分、中文写作、事件归组、事件复核、全文翻译为付费计费步骤；免费向量（embedding）不计入预算，默认硅基流动 `BAAI/bge-m3`。
- 配置里已有 `FreeModel` 标记：把某个付费步骤标为免费模型后，`ZeroPricedPaid` 检查不再把它当作零价付费步骤告警。改用免费模型时逐步骤打开此标记。
- 请求失败做 2 次指数退避重试；免费档常见的 429 限流会直接落到重试逻辑。
- 更换 embedding 模型会改变向量维度，需要重建向量索引，不能原地替换。

## 二、按步骤的推荐组合

| 步骤 | 首选 | 备选 | 依据 |
|---|---|---|---|
| 预筛、盲评打分 | 智谱 `GLM-4.7-Flash` | Groq `openai/gpt-oss-120b` | 智谱 200K 上下文、免费、JSON 模式有官方文档；Groq 免费档快但 TPM 仅 8K |
| 中文写作、全文翻译 | 智谱 `GLM-4.7-Flash` | Gemini `gemini-3.8-flash`；翻译可用硅基流动 `tencent/Hunyuan-MT-7B` | 智谱中文与长输出能力最好；Gemini 1M 上下文、65K 输出，但免费档数据用于改进产品 |
| 事件归组、事件复核 | 智谱 `GLM-4.7-Flash` | Groq `openai/gpt-oss-120b`、Cloudflare `@cf/meta/llama-3.1-8b-instruct` | 输出短，免费档的日限足够；JSON 模式均支持 |
| 向量召回 | 沿用硅基流动 `BAAI/bge-m3` | Cloudflare `@cf/baai/bge-m3`（零数据保留）、Gemini `gemini-embedding-2`（维度不同） | 沿用现模型避免重建索引；Cloudflare 同款模型且不训练数据 |

单机流水线每天数百次调用时，单一免费供应商的日限与 TPM 容易触顶。把不同步骤拆到不同供应商，并让短输出步骤走 Groq、长输出步骤走智谱，是可用性最高的组合。

## 三、长期免费档供应商

本节的「长期免费」指当前按量标价为 0、按请求计费（可能有速率限制），区别于第四节的一次性赠送或期限额度。标价随时可能调整，接入前核对来源页面。

### 1. 智谱 GLM（BigModel 开放平台）

- OpenAI 兼容 base URL：`https://open.bigmodel.cn/api/paas/v4/`
- 当前标价免费的 chat 模型：`GLM-4.7-Flash`（上下文 200K，输入、输出、缓存命中均标「免费」）、`GLM-4-Flash-250414`（128K）、`GLM-Z1-Flash`（128K）。`GLM-4.6V-Flash`、`GLM-4V-Flash`、`GLM-4.1V-Thinking-Flash` 为免费视觉模型。
- JSON 模式：官方「结构化输出」文档明确把 `response_format` 设为 `{"type":"json_object"}` 即开启，与网关现有写法一致。
- embedding：有 `Embedding-3`，属付费模型，未列入免费档。
- 注册：注册开放平台账号并创建 API Key，免费模型无需信用卡，需实名。
- 隐私：免费档的训练使用条款未在定价页写明，接入前查用户协议，标注未确认。
- 适用：本组中最适合直接承接全部 chat 步骤的免费供应商；200K 上下文充足，单次输出能否达到 8192 token 需按模型详情页确认或实测。
- 来源：https://docs.bigmodel.cn/cn/guide/start/pricing ；https://docs.bigmodel.cn/cn/guide/capabilities/struct-output ；https://docs.bigmodel.cn/cn/guide/start/quick-start

### 2. 硅基流动 SiliconFlow

- OpenAI 兼容 base URL：中国站 `https://api.siliconflow.cn/v1`；国际站 `https://api.siliconflow.com/v1`
- 当前标价免费的 chat 模型：`THUDM/GLM-Z1-9B-0414`、`tencent/Hunyuan-MT-7B`（翻译模型）；`PaddlePaddle/PaddleOCR-VL-1.5` 为免费视觉解析模型。
- 免费 embedding：`BAAI/bge-m3`、`BAAI/bge-large-zh-v1.5`、`BAAI/bge-large-en-v1.5`、`BAAI/bge-reranker-v2-m3`。
- JSON 模式：官方「JSON 模式」文档支持。
- 限速：官方给出语言模型 RPM 1000 至 10000、TPM 50000 至 5000000，向量模型 RPM 2000 至 10000，按账号与模型分别计算，超出返回 429；单个免费模型的精确值需看模型详情页，标注未确认。
- 注册：需实名认证；免费模型无需充值。
- 隐私：免费调用的数据训练条款未在文档页写明，标注未确认。
- 适用：向量召回沿用这里的 `BAAI/bge-m3`；翻译步骤可用 `tencent/Hunyuan-MT-7B`；`GLM-Z1-9B-0414` 可做预筛。
- 来源：https://www.siliconflow.cn/pricing ；https://docs.siliconflow.cn/docs/userguide/faqs/rate-limit-and-upgradation ；https://docs.siliconflow.cn/docs/userguide/guides/json-mode ；https://docs.siliconflow.cn/docs/api/embeddings-post

### 3. Google Gemini API

- OpenAI 兼容 base URL：`https://generativelanguage.googleapis.com/v1beta/openai/`
- 免费档 chat 模型：`gemini-4-hydrogen`、`gemini-3.8-flash`、`gemini-3.6-flash`、`gemini-3.5-flash-lite`、`gemini-3.1-flash-lite`、`gemma-4` 等，定价页 Free Tier 列标 Free of charge；`gemini-4-carbon`、`gemini-3.1-pro-preview` 等免费档不可用。
- 上下文与输出：`gemini-4-hydrogen`、`gemini-3.8-flash` 输入 1,048,576 token、输出 65,536 token，8192 输出有余量。
- 免费档速率：官方文档只说明速率按使用层级浮动、需登录 AI Studio 查看，精确 RPM/TPM/RPD 标注未确认。
- JSON 模式：官方 OpenAI 兼容层文档给出的是 `response_format` 传 JSON Schema（`json_schema`），网关现有 `{"type":"json_object"}` 是否被接受标注未确认；接入这条线路时建议改为 schema 或依赖提示词约束。
- embedding：`gemini-embedding-2`、`gemini-embedding-001` 免费档可用，默认 3072 维，可截断到 768/1536；与 `BAAI/bge-m3` 维度不同，切换需重建索引。
- 隐私：免费档的输入与输出会被用于改进 Google 产品；涉及未公开稿件时注意。
- 来源：https://aistudio.google.com/docs/pricing ；https://aistudio.google.com/docs/rate-limits ；https://aistudio.google.com/docs/openai ；https://aistudio.google.com/docs/embeddings

### 4. Groq

- OpenAI 兼容 base URL：`https://api.groq.com/openai/v1`
- 免费档模型：`openai/gpt-oss-120b`、`openai/gpt-oss-20b`、`qwen/qwen3.8-27b`，上下文 131,072 token、最大输出 65,536 token。
- 免费档限额（官方表格）：三个模型均 30 RPM、1,000 RPD、8,000 TPM、200,000 TPD。
- 关键冲突：8,000 TPM 小于网关固定的 `max_tokens=8192`，长文写作与翻译会立即 429。Groq 只适合短输出步骤，且需把 `max_tokens` 降到 2,000 至 4,000。
- JSON 模式：官方「JSON Object Mode」支持 `{"type":"json_object"}`，所有模型可用。
- embedding：不支持，API 无 `/embeddings`。
- 隐私：默认不保留推理请求数据，仅功能或排障需要时保留。
- 来源：https://console.groq.com/docs/rate-limits ；https://console.groq.com/docs/structured-outputs ；https://console.groq.com/docs/your-data

### 5. Cloudflare Workers AI

- OpenAI 兼容 base URL：`https://api.cloudflare.com/client/v4/accounts/{account_id}/ai/v1`
- 免费档模型：`@cf/meta/llama-3.1-8b-instruct`、`@cf/meta/llama-3.2-3b-instruct`、`@cf/deepseek-ai/deepseek-r1-distill-qwen-32b` 等；Kimi、GLM-5.2、DeepSeek-V4 系列等前沿模型需要付费计划。
- 免费额度：每天 10,000 Neurons，免费与付费计划都含；超出后免费档直接失败，每日 0:00 UTC 重置。按官方单价，`@cf/meta/llama-3.1-8b-instruct` 约等于每天 240 万输入 token 或 28.7 万输出 token。
- JSON 模式：支持 `json_object` 与 `json_schema`，列出的支持模型含 `@cf/meta/llama-3.1-8b-instruct`、`@cf/deepseek-ai/deepseek-r1-distill-qwen-32b`；JSON 模式不支持流式。
- embedding：`@cf/baai/bge-m3`、`@cf/baai/bge-large-en-v1.5`、`@cf/baai/bge-base-en-v1.5`，走 `/v1/embeddings`。
- 隐私：官方数据使用文档写明不使用客户内容训练模型，第三方模型供应商也不训练。
- 来源：https://developers.cloudflare.com/workers-ai/platform/pricing/ ；https://developers.cloudflare.com/workers-ai/features/json-mode/ ；https://developers.cloudflare.com/workers-ai/platform/data-usage/

### 6. OpenRouter（`:free` 模型）

- OpenAI 兼容 base URL：`https://openrouter.ai/api/v1`
- 免费模型：官方 `GET /api/v1/models` 中 prompt 与 completion 价格均为 0 的模型，代表性 ID 有 `stealth/tinsel-alpha`、`particle-ai/particle-1:free`、`baidu/ernie-5.5-flash-preview:free`、`nvidia/nemotron-3.5-lightning:free`、`google/gemma-4-26b-a4b-it:free`、`openrouter/free`（自动路由到免费模型）。
- 免费限额（官方 Limits 文档）：`:free` 模型 20 RPM；RPD 按历史累计购买额度，低于 10 美元为 50 RPD，达到 10 美元及以上为 1,000 RPD，0:00 UTC 重置。
- JSON 模式：官方支持 `json_schema` 结构化输出；不带 schema 的 `json_object` 取决于上游供应商，标注未确认。
- embedding：有 Embeddings API，免费额度未确认。
- 隐私：上游供应商政策各异，免费模型可能拿数据训练；账号设置可单独关闭免费模型的训练路由。
- 适用：模型多、上下文大，适合兜底与试验；20 RPM 对每天数百次调用偏紧，不宜作为唯一主链。
- 来源：https://openrouter.ai/api/v1/models ；https://openrouter.ai/docs/api-reference/limits ；https://openrouter.ai/docs/features/structured-outputs

### 7. 腾讯混元 Hunyuan

- OpenAI 兼容 base URL：`https://api.hunyuan.cloud.tencent.com/v1`
- 免费模型：`hunyuan-lite`，输入输出总长度 256K，官方降价公告调整为全面免费。
- JSON 模式：官方兼容 OpenAI 接口，但 `response_format` 支持情况未在已读页面确认，标注未确认，接入前需实测。
- embedding：无公开免费 embedding，标注未确认。
- 注册：腾讯云账号实名并开通混元服务。
- 来源：https://cloud.tencent.com/document/product/1729/97731

### 8. 百度智能云千帆

- OpenAI 兼容 base URL：`https://qianfan.baidubce.com/v2`
- 免费模型：官方公告载明 `ERNIE-Speed`、`ERNIE-Lite`、`ERNIE-Tiny` 系列 Tokens 后付费服务免费，含 `ERNIE-Speed-8K`、`ERNIE-Speed-128K`；公告较早，当前清单以控制台为准。
- JSON 模式：千帆有结构化输出能力，以所调模型文档为准。
- embedding：有向量模型，部分有免费额度，以官方文档为准。
- 来源：https://intl.cloud.baidu.com/zh/doc/WENXINWORKSHOP/s/wlwg8f1i3-intl ；https://cloud.baidu.com/doc/qianfan-api/

## 四、限时或试用额度供应商

| 供应商 | base URL | 免费内容 | 限制 | JSON 模式 | 备注 |
|---|---|---|---|---|---|
| 阿里云百炼 DashScope | `https://dashscope.aliyuncs.com/compatible-mode/v1`（新业务空间用专属域名） | 新用户每模型约 100 万 token | 90 天有效、仅北京地域、模型之间不互通 | 通义文本模型支持结构化输出 | 需实名，无信用卡 |
| 火山引擎豆包（方舟） | `https://ark.cn-beijing.volces.com/api/v3` | 安心体验模式每模型 50 万 token | 一次性、用尽自动暂停 | 结构化输出 beta | 协作奖励计划需授权数据，隐私敏感时不要开启 |
| Cerebras | `https://api.cerebras.ai/v1` | 5 美元试用额度 | 需验证支付方式、30 天过期；官方明确没有永久免费档 | 支持 json_object 与 json_schema | 适合短期压测 |
| Fireworks AI | `https://api.fireworks.ai/inference/v1` | 1 美元 starter credit | 用尽后需支付方式 | 支持 json_object 与 json_schema | 适合小规模质量对比 |
| Vercel AI Gateway | `https://ai-gateway.vercel.sh/v1` | 每月 5 美元 credits | 仅限 Free Tier 模型子集、限额低于付费档 | 部分免费模型带 structured-output 标签 | 免费模型 no_training 均不保证 |
| NVIDIA NIM | `https://integrate.api.nvidia.com/v1` | 注册赠送 credits | 数量与速率未确认 | 未确认 | 作为试验与备用 |
| Jina Embeddings | `https://api.jina.ai/v1/embeddings` | 试用 API Key，约 100 万 token | 以控制台为准 | 不适用（embedding） | `jina-embeddings-v5-text` small 支持 32K 上下文 |
| Cohere | `https://api.cohere.com` | Trial Key | 每月 1,000 次调用 | 不适用 | embed 限速 2,000 inputs/min |
| ModelScope 魔搭 | `https://api-inference.modelscope.cn/v1` | 每日 2,000 次 API-Inference | 单模型另有更低日限，需绑定阿里云账号 | 按模型而定，未确认 | 适合低频与原型 |

### 明确无免费档，应排除

| 供应商 | 结论 | 来源 |
|---|---|---|
| 月之暗面 Kimi | 按量计费，不提供免费档 | https://platform.kimi.com/docs/pricing/chat |
| Mistral La Plateforme | 免费模式不含 API 用量，API Key 调用返回 402 | https://docs.mistral.ai/deployment/laplateforme/tier/ |
| Together AI | 无免费试用，最低首次购买 15 美元 | https://docs.together.ai/docs/billing-credits |
| Chutes | 官方 FAQ 明确当前没有免费档 | https://chutes.ai/pricing |
| Hugging Face Inference Providers | 免费账号月度额度为 None | https://huggingface.co/docs/inference-providers/pricing |
| Scaleway Generative APIs | 配额需先绑定有效支付方式，无赠送额度 | https://www.scaleway.com/en/docs/generative-apis/ |
| GitHub Models | 2026 年 7 月 30 日已完全下线 | https://docs.github.com/en/github-models |
| SambaNova Cloud | 文档站点拒绝自动抓取，免费档与限额未确认 | https://docs.sambanova.ai/cloud/docs/get-started/rate-limits |

## 五、embedding 免费来源汇总

| 供应商 | 接口 | 免费模型 | 维度与上下文 | 说明 |
|---|---|---|---|---|
| 硅基流动 | `/embeddings` | `BAAI/bge-m3`、`BAAI/bge-large-zh-v1.5`、`BAAI/bge-large-en-v1.5` | bge-m3 多语言、8K 上下文 | 项目现用，直接沿用 |
| Cloudflare Workers AI | `/v1/embeddings` | `@cf/baai/bge-m3`、`@cf/baai/bge-base-en-v1.5` | bge-m3 同款；bge-base 768 维、512 token | 零数据保留 |
| Google Gemini | `/v1beta/openai/embeddings` | `gemini-embedding-2`、`gemini-embedding-001` | 默认 3072 维，可截断到 768/1536 | 维度不同，切换需重建索引 |
| 阿里云百炼 | `/embeddings` | `text-embedding-v3`、`text-embedding-v4` | — | 新用户每模型 100 万 token、90 天 |
| Jina | `/v1/embeddings` | `jina-embeddings-v5-text` | small 32K 上下文 | 试用额度约 100 万 token |
| Ollama 本地 | `/v1/embeddings`、`/api/embed` | `nomic-embed-text`、`mxbai-embed-large`、`bge-m3` | 视模型 | 零成本、数据不出本机，需要自有算力 |

## 六、接入前必须核对的点

| 检查项 | 说明 |
|---|---|
| JSON 模式写法 | 网关固定发送 `{"type":"json_object"}`。智谱、硅基流动、Groq、Cloudflare 的官方文档明确接受这一写法；Gemini 兼容层文档只给出 `json_schema`；腾讯混元未确认。接入 Gemini 或混元前先做一次真实调用验证。 |
| 单次输出 8192 | 多个免费小模型的最大输出 token 未在定价页给出，标注未确认；接入前用实际提示词验证输出不被截断。 |
| TPM 与输出预算 | Groq 免费档 8,000 TPM，单次 `max_tokens=8192` 就会触顶；这类供应商只承接短输出步骤，或调整 `max_tokens`。 |
| 日限与流水线规模 | 每天数百次调用会很快用完 OpenRouter 50 RPD、ModelScope 单模型日限、Cerebras 5 美元额度、火山 50 万 token。长期方案应落在智谱、硅基流动、Cloudflare、Gemini 这类长期免费档。 |
| 数据训练 | Gemini 免费档会把输入输出用于改进产品；火山「协作奖励计划」需授权数据；Cloudflare 与 Ollama 不训练、数据不出本机。私密稿件优先走不训练数据的供应商。 |
| 维度与索引 | 更换 embedding 模型会改变向量维度，需要重建向量索引。沿用 `BAAI/bge-m3` 可避免重建。 |
| 质量差异 | 免费小模型在中文写作与双次盲评上的稳定性弱于付费大模型，切换后先用历史资料做一轮对比评分。 |
| 429 与重试 | 网关只做 2 次指数退避重试；免费供应商限流常见，建议把不同步骤分散到不同供应商以降低单点限流。 |

## 七、按现状可执行的配置

| 步骤 | BaseURL | Model | FreeModel | 价格 |
|---|---|---|---|---|
| 预筛 | `https://open.bigmodel.cn/api/paas/v4/` | `GLM-4.7-Flash` | 是 | 全 0 |
| 盲评打分 | `https://open.bigmodel.cn/api/paas/v4/` | `GLM-4.7-Flash` | 是 | 全 0 |
| 中文写作 | `https://open.bigmodel.cn/api/paas/v4/` | `GLM-4.7-Flash` | 是 | 全 0 |
| 事件归组 | `https://open.bigmodel.cn/api/paas/v4/` | `GLM-4.7-Flash` | 是 | 全 0 |
| 事件复核 | `https://open.bigmodel.cn/api/paas/v4/` | `GLM-4.7-Flash` | 是 | 全 0 |
| 全文翻译 | `https://api.siliconflow.cn/v1` | `tencent/Hunyuan-MT-7B` | 是 | 全 0 |
| 免费向量 | `https://api.siliconflow.cn/v1` | `BAAI/bge-m3` | 不适用 | 全 0 |

向量模型保持不变，避免重建索引；其余步骤统一走智谱 `GLM-4.7-Flash`，把翻译单独放到硅基流动的免费翻译模型。Groq 与 Cloudflare 作为备选通道，在智谱限流时切换。