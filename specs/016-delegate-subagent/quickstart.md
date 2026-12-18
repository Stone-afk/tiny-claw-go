# 离线验收指南

STON-86 · v1 · 在候选提交的独立干净工作树内，从模块根执行。需 Go 1.25、已缓存的依赖和可用的竞态检测环境。无需模型账号。

```sh
export GOPROXY=off
go test -race -count=1 -v -run '^TestSubagentDelegation$' ./internal/engine
go test -race ./internal/engine ./internal/tools
go test -count=1 ./cmd/claw
go build ./cmd/claw
```

只让测试在 `t.TempDir()` 内创建样例，使用脚本化 Provider。越界目标放在同一临时目录下、工作区之外的兄弟目录。无需运行构建产物。提交前确认未包含二进制文件。

| 证据 | 预期 |
| --- | --- |
| 子请求记录 | 角色与任务 → 读索引 → 依据回执读构建文件 → 返回带出处的摘要。子模型实际看见填充标记。 |
| 主请求记录与 Session | 委派 → 收到原编号摘要 → 写 `report.md` → 回答。仅主线一次写入，报告含路径和值。无子工具回执和填充标记。 |
| 倒序读取、错误、取消 | 两项同时进入且逆序完成，下一轮按原 ID 排列。缺失文件在子侧可恢复。取消后无新请求且无悬挂读取。 |
| 能力与预算 | 禁用工具、越界路径和链接均失败。拒绝时底层执行为零。第十轮文本有效，持续调用时恰好十次推理。 |

交接时列出提交、Tree SHA、变更文件、实际命令与结果、主子消息各一份脱敏摘要及[模型注入位置](contracts/subagent.md)。实际证据以执行记录为准。
