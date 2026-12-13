// Package schema 定义 Provider、工具和 Engine 共用的消息类型。
package schema

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type ToolDefinition struct {
	Name        string
	Description string
}

// ToolCall 在本阶段只接收一个文本参数。
type ToolCall struct {
	ID    string
	Name  string
	Input string
}

type Message struct {
	Role       Role
	Content    string
	ToolCall   *ToolCall // 助手可在一轮中请求一次工具调用。
	ToolCallID string    // 工具结果对应的调用 ID。
}
