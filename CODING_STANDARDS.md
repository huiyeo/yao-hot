# CODING_STANDARDS.md

在 review 阶段阅读。实现阶段读 `AGENTS.md`；本文件只收 CI 兜不住的判读型规则，机械规则交给 `script/check.sh` 与 CI。

## 语言与术语

- 注释写中文，标识符与术语保留英文。
- 面向用户与文档的名词用根目录 `GLOSSARY.md` 的词汇（如「信源」「资料」「关注领域」「模型步骤」）；出现新概念先补 `GLOSSARY.md` 或 `docs/adr/`。

## 错误与失败

- 出错位置直接返回 `error` 或让进程崩溃，不吞错、不降级填默认值、不加兜底重试掩盖失败；重试只用于明确可重试的外部瞬时错误。
- 外部调用要有超时与上下文取消。

## 测试

- 行为改动配测试，覆盖成功与关键失败路径；集成路径用真实 SQLite 临时库，不 mock。
- 禁止用 mock、伪造数据或只为让测试变绿的方式绕过问题。

## 解析与依赖

- 成熟文件格式用标准库或第三方库解析（`encoding/xml`、`encoding/json` 等），不手写字符串或字节流解析器。
- 不为省依赖而重造轮子。

## 结构

- 逻辑放回既有分层：`internal/domain` 纯领域、`internal/store` 持久化与迁移、`internal/ingest` 采集解析、`internal/web` 传输与模板、`internal/llm` 网关。
- 新表结构走 `internal/store/migrations.go` 顺序迁移，可重复执行、只改受影响行。

## 审查输出

- 每条问题给出文件与行号、违反的规则、期望行为；判读型分歧以 `GLOSSARY.md` 与 ADR 为准。
