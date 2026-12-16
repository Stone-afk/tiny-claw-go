# STON-46 · 开发与验收任务

08-v1 · [规格](spec.md) · [实施方案](plan.md)

| 顺序 | 负责人 | 工作与证据 |
|---|---|---|
| 1 | Go 开发 | 核对独立工作树、前置工具及规格，记录基线与依赖来源。 |
| 2 | Go 开发 | AC-01 至 AC-03 用 TestActionBatch 核对全部启动、逆序完成、中间失败、零次、单次及四种串行批次。 |
| 3 | Go 开发 | AC-04 用 TestBatchExit、TestCancellationStopsDispatch 和 TestRealDispatchAndBudget 核对停止派发、汇合及预算。 |
| 4 | Go 开发 | AC-05 用 TestReadObservation、TestDemoLifecycle、TestLocalEntry 及全仓回归核对入口、输出、清理和隔离。记录候选提交与 Tree。 |
| 5 | QA-01、QA-02 | 主管安排双方在各自独立工作树核对同一 Tree。分别独立验证用户流程与回归、边界与异常，再交换证据复跑关键反例。 |
| 6 | 主管与原开发 | 未通过交原开发修复，换版重新复验。同版证据齐备后主管审核，分别记录推送核验及关单。 |

## 验证命令

```sh
go test -race ./...
go test -race -count=10 ./internal/engine
LLM_PROTOCOL= CLAW_LOCAL_DEMO= go run ./cmd/claw
```
