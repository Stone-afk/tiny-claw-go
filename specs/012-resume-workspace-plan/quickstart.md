# STON-80 离线验证与第 14 讲交接

在候选工作树根目录用 Go 1.25 和项目依赖执行。模型使用脚本替身，协议测试捕获本地请求。

```sh
git rev-parse HEAD 'HEAD^{tree}'
git status --short
go test ./internal/context ./internal/engine ./internal/provider -run 'TestPlanModePrompt|TestResumePlan|TestAssistantToolOnly' -count=1 -v
go test ./internal/context ./internal/engine ./internal/provider -v
go test ./...
```

确认三个具名测试都实际执行。保存命令结果、受测 Tree、按调用 ID 记录的文件操作顺序与两次启动的勾选数。

1. 关闭模式时对照旧提示，开启时检查四种文件状态和验收顺序。普通入口不增加文件工具。
2. 临时目录首次生成颜色表，读回验证内容后只勾第一项。修改尚未完成的第二项并重启。新会话首次请求无旧对话，先读记录，按新要求核行数并只改第二项。计划保持相同，累计只写一次表格。
3. 另测产物已写但尚未勾选、缺单文件、证据不足、勾选失败。核对文件字节、原始结果和下一轮实际输入，避免单靠最终回答判定。
4. 观察同轮摘要、纯工具调用、成组历史、下一轮配对及行动展示。保留超预算拒发、取消与终端演示的回归覆盖。

## 第 14 讲

`edit_file` 匹配失败时，让 Registry 已返回的 `ToolResult.Output` 原样进入同一 Session 的结果消息，沿用该调用 ID。Reporter 报告失败。举例来说，找不到原文时保留“请重新读取文件”，下一轮先读最新待办、确认唯一目标再尝试编辑。失败步骤保持未勾选。保留公开失败文本，避免暴露底层路径或以展示预览替代原件。自动附加修复建议留给 STON-81。
