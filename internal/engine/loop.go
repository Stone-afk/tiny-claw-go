package engine

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const maxToolCalls = 8

type AgentEngine struct {
	provider provider.LLMProvider
	registry tools.Registry
	WorkDir  string
	output   io.Writer
}

func NewAgentEngine(model provider.LLMProvider, registry tools.Registry, workDir string) *AgentEngine {
	return &AgentEngine{provider: model, registry: registry, WorkDir: workDir, output: os.Stdout}
}

func (e *AgentEngine) Run(ctx context.Context, userPrompt string) error {
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Printf("starting task work_dir=%q", e.WorkDir)
	history := []schema.Message{
		{Role: schema.RoleSystem, Content: "You are a helpful assistant. Use available tools when needed."},
		{Role: schema.RoleUser, Content: userPrompt},
	}
	calls := 0
	for round := 1; ; round++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		logger.Printf("round=%d", round)
		reply, err := e.provider.Generate(ctx, history, e.registry.GetAvailableTools())
		if err != nil {
			return fmt.Errorf("provider: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if reply == nil {
			return fmt.Errorf("provider returned nil reply")
		}
		if reply.Role != schema.RoleAssistant {
			return fmt.Errorf("expected assistant reply, got %q", reply.Role)
		}
		history = append(history, *reply)
		if reply.Content != "" {
			if _, err := fmt.Fprintln(e.output, reply.Content); err != nil {
				return fmt.Errorf("output: %w", err)
			}
		}
		if len(reply.ToolCalls) == 0 {
			logger.Printf("task complete")
			return nil
		}
		for _, call := range reply.ToolCalls {
			if err := ctx.Err(); err != nil {
				return err
			}
			if call.ID == "" || call.Name == "" {
				return fmt.Errorf("tool call requires an ID and name")
			}
			if calls >= maxToolCalls {
				return fmt.Errorf("tool call limit (%d) reached", maxToolCalls)
			}
			result := e.registry.Execute(ctx, call)
			calls++
			logger.Printf("tool_call_id=%q name=%q is_error=%t", call.ID, call.Name, result.IsError)
			history = append(history, schema.Message{Role: schema.RoleUser, Content: result.Output, ToolCallID: call.ID})
		}
	}
}
