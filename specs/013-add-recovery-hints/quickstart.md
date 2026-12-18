# 离线验证

STON-81 · v1 · 在项目根目录使用 Go 1.25、已缓存模块与现有受信任的本地 Go 安装。不需要模型密钥。

```sh
go test -count=1 -v -run '^(TestRecovery|TestRecoveryInRun|TestBashExitStatus)$' ./internal/context ./internal/engine ./internal/tools
go test -race ./internal/context ./internal/engine ./internal/tools
go test ./...
```

1. 确认三个指定测试实际执行。表测覆盖七类正例和所有对照，逐字比对前缀并计数指南。
2. 在 `t.TempDir()` 创建内容为 `red` 的文件。假 Provider 首次提出带多余注释的替换，再依据失败建议请求读取，最后依据读回内容将唯一一处 `red` 改成 `blue`。核对写前、写后字节、三次调用、三个编号和原始失败样本。并发反例用同步信号控制两次读取逆序完成。
3. 通过 `NewBashToolWithRunner` 为合法请求运行固定的 `/bin/bash -c 'exit 7'`。另测有诊断的非零退出、受控超时、取消和成功。核对标志、诊断、截断和执行次数。生产许可列表保持原样。
4. 核对旧计划恢复、工作区边界、日志脱敏和请求预算测试。提交证据包括版本、测试命令与结果、[首个失败样本](contracts/recovery.md)，只用合成数据。
