package tools

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type Tool struct {
	Description string
	Run         func(context.Context, string) (string, error)
}

type Registry map[string]Tool

func (r Registry) Definitions() []schema.ToolDefinition {
	defs := make([]schema.ToolDefinition, 0, len(r))
	for _, name := range slices.Sorted(maps.Keys(r)) {
		defs = append(defs, schema.ToolDefinition{Name: name, Description: r[name].Description})
	}
	return defs
}

func (r Registry) Execute(ctx context.Context, call schema.ToolCall) (string, error) {
	tool, ok := r[call.Name]
	if !ok {
		return "", fmt.Errorf("unknown tool %q", call.Name)
	}
	if tool.Run == nil {
		return "", fmt.Errorf("tool %q has no handler", call.Name)
	}
	return tool.Run(ctx, call.Input)
}
