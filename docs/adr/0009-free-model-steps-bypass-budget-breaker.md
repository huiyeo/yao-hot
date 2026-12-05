# 免费模型步骤跳过预算熔断

预算熔断（代码中为 `ErrBudgetTripped`）的本意是限制每月的付费花费。把预筛、盲评打分、中文写作、事件归组、事件复核、全文翻译全部换成零价模型后，这些步骤不再产生花费，但 `invokePaidChat` 仍在 `budget.Tripped` 时统一返回错误，历史付费花费触发的熔断会连带停掉这些免费步骤。因此决定：`ModelStepConfig.FreeModel` 为真的步骤跳过熔断检查，与 embedding 现有的处理保持一致；编排层 `Processor.ProcessPending` 在熔断时记录状态后继续执行，付费步骤仍由网关统一拦截。熔断的语义从「停一切模型处理」收窄为「只停付费处理」。

## Consequences

熔断期内免费步骤继续调用上游，上游的免费额度与限速成为唯一约束；`RecordModelUsage` 仍照常写入零价记录，月度花费保持 0 元。若将来某个标为 `FreeModel` 的步骤改为收费模型，必须同时关掉该标记，否则熔断不会拦住它。