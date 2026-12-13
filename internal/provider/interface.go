package provider

import (
	"context"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type LLMProvider interface {
	Generate(ctx context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error)
}
