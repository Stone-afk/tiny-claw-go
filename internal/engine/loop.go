package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const maxToolCalls = 8

var ErrTurnLimit = errors.New("action turn limit reached")

type AgentEngine struct {
	provider        provider.LLMProvider
	buildPrompt     func(string, bool) schema.Message
	openRegistry    RegistryFactory
	defaultDir      string
	EnableThinking  bool
	PlanMode        bool
	MaxRequestBytes int
	MaxTurns        int // Nonpositive values allow one final answer after maxToolCalls single calls.
}

// RegistryFactory returns tools for exactly dir and an optional per-run closer.
type RegistryFactory func(dir string) (tools.Registry, io.Closer, error)

func NewWorkspaceEngine(model provider.LLMProvider, open RegistryFactory, enableThinking, planMode bool) *AgentEngine {
	return &AgentEngine{
		provider: model, buildPrompt: session.BuildPrompt, openRegistry: open,
		EnableThinking: enableThinking, PlanMode: planMode, MaxRequestBytes: 3000,
	}
}

// NewAgentEngine borrows a registry already bound to one workspace.
func NewAgentEngine(model provider.LLMProvider, registry tools.Registry, workDir string, enableThinking, planMode bool) *AgentEngine {
	e := NewWorkspaceEngine(model, func(dir string) (tools.Registry, io.Closer, error) {
		if dir != workDir {
			return nil, nil, errors.New("registry workspace mismatch")
		}
		return registry, nil, nil
	}, enableThinking, planMode)
	e.defaultDir = workDir
	return e
}

func (e *AgentEngine) DefaultDir() string { return e.defaultDir }

// Enqueue reserves a turn synchronously. Run the returned task exactly once.
func (e *AgentEngine) Enqueue(ctx context.Context, s *session.Session, input string, r Reporter) func() error {
	return s.Enqueue(ctx, func() error {
		s.Append(schema.Message{Role: schema.RoleUser, Content: input})
		return e.Run(ctx, s, r)
	})
}

func (e *AgentEngine) Handle(ctx context.Context, s *session.Session, input string, r Reporter) error {
	return e.Enqueue(ctx, s, input, r)()
}

// Run requires the caller to own the turn and have appended the user input.
func (e *AgentEngine) Run(ctx context.Context, s *session.Session, reporter Reporter) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	registry, closer, err := e.openRegistry(s.WorkDir)
	if err != nil {
		return err
	}
	if closer != nil {
		defer func() {
			if closeErr := closer.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}()
	}
	if registry == nil {
		return errors.New("missing workspace registry")
	}
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Print(`starting task work_dir="[redacted]"`)
	system := e.buildPrompt(s.WorkDir, e.PlanMode)
	compactor := session.NewCompactor(e.MaxRequestBytes, 6)
	calls := 0
	var reminders ReminderInjector
	maxTurns := e.MaxTurns
	if maxTurns <= 0 {
		maxTurns = maxToolCalls + 1
	}
	for round := 1; ; round++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if round > maxTurns {
			return fmt.Errorf("%w (%d)", ErrTurnLimit, maxTurns)
		}
		stages := []string{"Action"}
		if e.EnableThinking {
			stages = []string{"Thinking", "Action"}
		}
		var thought string
		var reply *schema.Message
		var labels map[string]string
		for _, stage := range stages {
			if err := ctx.Err(); err != nil {
				return err
			}
			var definitions []schema.ToolDefinition
			if stage == "Action" {
				definitions = registry.GetAvailableTools()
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
			limit := 20
			if thought != "" {
				limit--
			}
			history := append([]schema.Message{system}, s.GetWorkingMemory(limit)...)
			if thought != "" {
				history = append(history, schema.Message{Role: schema.RoleAssistant, Content: thought})
			}
			history = compactor.Compact(history)
			if size := session.EstimateBytes(history); size > compactor.MaxChars {
				return fmt.Errorf("%s request byte budget exceeded (estimated=%d, limit=%d)", stage, size, compactor.MaxChars)
			}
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
			if stage == "Thinking" {
				thought = reply.Content
			}
		}
		record := *reply
		if summary := strings.TrimSpace(thought); summary != "" {
			record.Content = preview(summary)
			if reply.Content != "" {
				record.Content += "\n" + reply.Content
			}
		}
		if len(reply.ToolCalls) == 0 {
			s.Append(record)
		}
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
		results, err := executeBatch(ctx, registry, logger, reporter, labels, reply.ToolCalls, maxToolCalls-calls)
		if err != nil {
			return err
		}
		calls += len(results)
		group := make([]schema.Message, len(results)+1)
		group[0] = record
		for i, result := range results {
			call := record.ToolCalls[i]
			output := result.Output
			if result.IsError {
				output = (session.RecoveryManager{}).AnalyzeAndInject(call.Name, output)
			}
			group[i+1] = schema.Message{Role: schema.RoleUser, Content: output, ToolCallID: call.ID}
		}
		s.Append(group...)
		for i, result := range results {
			if reminder := reminders.CheckAndInject(record.ToolCalls[i], result); reminder != nil {
				s.Append(*reminder)
			}
		}
	}
}

func executeBatch(ctx context.Context, registry tools.Registry, logger *log.Logger, reporter Reporter, labels map[string]string, batch []schema.ToolCall, remaining int) ([]schema.ToolResult, error) {
	// Duplicate IDs make the whole batch ambiguous. Reject before any tool
	// starts, including a write that might otherwise run in the prefix.
	seen := make(map[string]bool)
	parallel := len(batch) > 1
	for _, call := range batch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if call.ID != "" && seen[call.ID] {
			return nil, errors.New("duplicate tool call ID in batch")
		}
		seen[call.ID] = true
		if call.Name != "read_file" {
			parallel = false
		}
	}

	// Preserve prefix execution on budget or validation errors. Join any reads
	// already started before returning control to the workspace owner.
	results := make([]schema.ToolResult, min(len(batch), remaining))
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
		result := registry.Execute(ctx, call)
		if reporter != nil {
			reporter.OnToolResult(ctx, label, preview(result.Output), result.IsError)
		}
		logger.Printf("tool_seq=%d is_error=%t", maxToolCalls-remaining+i+1, result.IsError)
		results[i] = result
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
	return results, ctx.Err()
}
