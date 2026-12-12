package engine

import (
	"context"
	"fmt"

	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const maxToolCalls = 8

type Engine struct {
	Provider provider.Provider
	Tools    tools.Registry
}

func (e Engine) Run(ctx context.Context, input string) (string, error) {
	history := []schema.Message{{Role: schema.RoleUser, Content: input}}
	defs := e.Tools.Definitions()
	for calls := 0; ; calls++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		reply, err := e.Provider.Respond(ctx, history, defs)
		if err != nil {
			return "", fmt.Errorf("provider: %w", err)
		}
		if reply.Role != schema.RoleAssistant {
			return "", fmt.Errorf("expected assistant reply, got %q", reply.Role)
		}
		call := reply.ToolCall
		if call == nil {
			return reply.Content, nil
		}
		if call.ID == "" || call.Name == "" {
			return "", fmt.Errorf("tool call requires an ID and name")
		}
		if calls >= maxToolCalls {
			return "", fmt.Errorf("tool call limit (%d) reached", maxToolCalls)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		result, err := e.Tools.Execute(ctx, *call)
		if err != nil {
			return "", fmt.Errorf("tool call %q (%s): %w", call.ID, call.Name, err)
		}
		history = append(history, reply, schema.Message{
			Role: schema.RoleTool, Content: result, ToolCallID: call.ID,
		})
	}
}
