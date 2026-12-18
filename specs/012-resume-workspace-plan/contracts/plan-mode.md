# STON-80 接口约定

- CLI 沿用位置参数任务文本。正常配置模型的终端入口显式设置 `CLAW_PLAN_MODE=1` 时在 `./workspace` 续做。默认关闭，原演示与飞书保持关闭。离线验收使用脚本化模型，不需要真实密钥。
- 在 `NewAgentEngine`、`NewWorkspaceEngine` 现有参数末尾增加 `planMode bool`，保留原有工作区绑定和 `enableThinking` 语义。同步所有调用方。引擎每次 Run 只构造一份 System。
- 启用计划时先确认根目录两份记录的状态。双缺时按计划、待办的顺序创建。双全时先读两份再执行。仅存一份时先读原件和可验证产物，只补缺项。状态不明要说明原因并停止猜测。上述步骤是给模型的规约，文件正文经已有 ToolCall 读写。
- Thinking 无工具，向 Action 传递当轮文本。历史只记录一条包含简短计划摘要和行动结果的助手消息及其调用。Reporter 沿用进度和工具事件，`OnMessage` 仅展示非空 Action 正文。
- OpenAI 兼容请求中纯调用助手显式携带 `"content":""`、完整 `tool_calls`，后续 `tool_call_id` 逐一对应。Anthropic 使用 `tool_use` 与 `tool_result`，无需空文本块。
