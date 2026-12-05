# 按端点适配请求字段，不新增每步配置字段

免费供应商对请求字段的支持不一致：智谱对话接口的 `response_format` 字段说明写「仅 GLM-5.3 系列及以上支持」，而 GLM-4.7-Flash 模型页又声称支持结构化输出；GLM-4.7 系列默认开启思考，需要按步骤关闭；Groq 已弃用 `max_tokens`，改用 `max_completion_tokens`。这些差异只与供应商端点有关，与每个步骤的业务含义无关。因此决定沿用现有 `isDeepSeekEndpoint` 的端点判断思路，在 `buildChatRequest` 内按端点决定是否发送 `response_format`、是否发送 `thinking`、以及用 `max_tokens` 还是 `max_completion_tokens`，不新增数据库字段与后台表单项。

## Considered Options

- **给 `ModelStepConfig` 增加 `response_format` 开关、`max_tokens` 数值与思考开关三个字段**：需要改 SQLite 表结构、写迁移、扩后台表单，而这三个值的正确取值完全由供应商决定，交给站主手填只会多出填错的机会。
- **由站主在提示词里自己处理 JSON 与思考**：模型请求层的能力开关无法用提示词可靠替代。

## Consequences

接入新的免费供应商时要在 `internal/llm/gateway.go` 增加一段端点判断分支，配置层看不到这些差异；供应商文档变动时只改代码一处，不用迁移数据。