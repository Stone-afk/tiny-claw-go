package provider

import (
	"context"
	"fmt"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type Provider interface {
	Respond(ctx context.Context, history []schema.Message, tools []schema.ToolDefinition) (schema.Message, error)
}

// LocalEcho 演示两轮对话：先请求 echo，再用工具结果回答。
type LocalEcho struct{}

func (LocalEcho) Respond(_ context.Context, history []schema.Message, _ []schema.ToolDefinition) (schema.Message, error) {
	if len(history) == 0 {
		return schema.Message{}, fmt.Errorf("local echo requires a message")
	}
	last := history[len(history)-1]
	switch last.Role {
	case schema.RoleUser:
		return schema.Message{
			Role:     schema.RoleAssistant,
			ToolCall: &schema.ToolCall{ID: "echo-1", Name: "echo", Input: last.Content},
		}, nil
	case schema.RoleTool:
		return schema.Message{Role: schema.RoleAssistant, Content: last.Content}, nil
	default:
		return schema.Message{}, fmt.Errorf("unexpected role %q", last.Role)
	}
}
