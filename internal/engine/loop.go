package engine

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"sync"

	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const maxToolCalls = 8

type AgentEngine struct {
	provider       provider.LLMProvider
	registry       tools.Registry
	WorkDir        string
	EnableThinking bool
	output         io.Writer
}

func NewAgentEngine(model provider.LLMProvider, registry tools.Registry, workDir string, enableThinking bool) *AgentEngine {
	return &AgentEngine{provider: model, registry: registry, WorkDir: workDir, EnableThinking: enableThinking, output: os.Stdout}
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
		stages := []string{"Action"}
		if e.EnableThinking {
			stages = []string{"Thinking", "Action"}
		}
		var reply *schema.Message
		for _, stage := range stages {
			if err := ctx.Err(); err != nil {
				return err
			}
			var definitions []schema.ToolDefinition
			if stage == "Action" {
				definitions = e.registry.GetAvailableTools()
			}
			logger.Printf("round=%d stage=%s", round, stage)
			var err error
			reply, err = e.provider.Generate(ctx, history, definitions)
			if err != nil {
				return fmt.Errorf("%s: %w", stage, err)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if reply == nil {
				return fmt.Errorf("%s: provider returned nil reply", stage)
			}
			if reply.Role != schema.RoleAssistant {
				return fmt.Errorf("%s: expected assistant reply, got %q", stage, reply.Role)
			}
			if stage == "Thinking" && reply.Content != "" {
				history = append(history, schema.Message{Role: schema.RoleAssistant, Content: reply.Content})
				logger.Printf("plan=%q", reply.Content)
			}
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
		observations, err := e.executeBatch(ctx, logger, reply.ToolCalls, maxToolCalls-calls)
		if err != nil {
			return err
		}
		calls += len(observations)
		history = append(history, observations...)
	}
}

func (e *AgentEngine) executeBatch(ctx context.Context, logger *log.Logger, batch []schema.ToolCall, remaining int) ([]schema.Message, error) {
	parallel := len(batch) > 1
	for _, call := range batch {
		if call.Name != "read_file" {
			parallel = false
			break
		}
	}

	// Preserve prefix execution on budget or validation errors. Join any reads
	// already started before returning control to the workspace owner.
	observations := make([]schema.Message, min(len(batch), remaining))
	execute := func(i int, call schema.ToolCall) {
		result := e.registry.Execute(ctx, call)
		logger.Printf("tool_call_id=%q name=%q is_error=%t", call.ID, call.Name, result.IsError)
		observations[i] = schema.Message{Role: schema.RoleUser, Content: result.Output, ToolCallID: call.ID}
	}
	var wg sync.WaitGroup
	var err error
	for i, call := range batch {
		if err = ctx.Err(); err != nil {
			break
		}
		if call.ID == "" || call.Name == "" {
			err = fmt.Errorf("tool call requires an ID and name")
			break
		}
		if i >= remaining {
			err = fmt.Errorf("tool call limit (%d) reached", maxToolCalls)
			break
		}
		if !parallel {
			execute(i, call)
			continue
		}
		wg.Add(1)
		go func(idx int, c schema.ToolCall) {
			defer wg.Done()
			if ctx.Err() == nil {
				execute(idx, c)
			}
		}(i, call)
	}
	wg.Wait()
	if err != nil {
		return nil, err
	}
	return observations, ctx.Err()
}
