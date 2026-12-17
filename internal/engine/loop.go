package engine

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/stone/tiny-claw-go/internal/prompt"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const maxToolCalls = 8

type AgentEngine struct {
	provider       provider.LLMProvider
	buildPrompt    func(string) schema.Message
	registry       tools.Registry
	WorkDir        string
	EnableThinking bool
}

func NewAgentEngine(model provider.LLMProvider, registry tools.Registry, workDir string, enableThinking bool) *AgentEngine {
	return &AgentEngine{buildPrompt: prompt.Build, provider: model, registry: registry, WorkDir: workDir, EnableThinking: enableThinking}
}

func (e *AgentEngine) Run(ctx context.Context, userPrompt string, reporter Reporter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Printf("starting task work_dir=%q", e.WorkDir)
	history := []schema.Message{
		e.buildPrompt(e.WorkDir),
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
		var labels map[string]string
		for _, stage := range stages {
			if err := ctx.Err(); err != nil {
				return err
			}
			var definitions []schema.ToolDefinition
			if stage == "Action" {
				definitions = e.registry.GetAvailableTools()
				// Snapshot trusted display names before handing definitions to the provider.
				if reporter != nil {
					labels = make(map[string]string, len(definitions))
					for _, def := range definitions {
						labels[def.Name] = def.Name
					}
				}
			} else if reporter != nil {
				reporter.OnThinking(ctx)
				if err := ctx.Err(); err != nil {
					return err
				}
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
			}
		}
		history = append(history, *reply)
		if reporter != nil && reply.Content != "" {
			reporter.OnMessage(ctx, reply.Content)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(reply.ToolCalls) == 0 {
			logger.Printf("task complete")
			return nil
		}
		observations, err := e.executeBatch(ctx, logger, reporter, labels, reply.ToolCalls, maxToolCalls-calls)
		if err != nil {
			return err
		}
		calls += len(observations)
		history = append(history, observations...)
	}
}

func (e *AgentEngine) executeBatch(ctx context.Context, logger *log.Logger, reporter Reporter, labels map[string]string, batch []schema.ToolCall, remaining int) ([]schema.Message, error) {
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
		label := labels[call.Name]
		if label == "" {
			label = "未知工具"
		}
		if reporter != nil {
			reporter.OnToolCall(ctx, label, string(call.Arguments))
		}
		if ctx.Err() != nil {
			return
		}
		result := e.registry.Execute(ctx, call)
		if reporter != nil {
			reporter.OnToolResult(ctx, label, preview(result.Output), result.IsError)
		}
		logger.Printf("tool_seq=%d is_error=%t", maxToolCalls-remaining+i+1, result.IsError)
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
