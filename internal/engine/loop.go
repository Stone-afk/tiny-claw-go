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
	"github.com/stone/tiny-claw-go/internal/observability"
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
	RequireTrace    bool // Propagate export failures for callers that require a durable trace.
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
	ctx, run := observability.StartRun(ctx, s.ID)
	logger := log.New(os.Stderr, "", log.LstdFlags)
	defer func() {
		run.EndSpan(observability.Status(err))
		if exportErr := observability.ExportTraceToFile(s.WorkDir, run); exportErr != nil {
			if e.RequireTrace {
				err = errors.Join(err, fmt.Errorf("trace export failed: %w", exportErr))
			} else {
				logger.Printf("trace export failed: %v", exportErr)
			}
		}
	}()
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
	logger.Print(`starting task work_dir="[redacted]"`)
	system := e.buildPrompt(s.WorkDir, e.PlanMode)
	compactor := session.NewCompactor(e.MaxRequestBytes, 6)
	calls := 0
	var reminders ReminderInjector
	maxTurns := e.MaxTurns
	if maxTurns <= 0 {
		maxTurns = maxToolCalls + 1
	}
	runTurn := func(round int) (done bool, err error) {
		ctx, turn := observability.StartSpan(ctx, fmt.Sprintf("Turn-%d", round))
		defer func() { turn.EndSpan(observability.Status(err)) }()
		stages := []string{"Action"}
		if e.EnableThinking {
			stages = []string{"Thinking", "Action"}
		}
		var thought string
		var reply *schema.Message
		var labels map[string]string
		for _, stage := range stages {
			if err := ctx.Err(); err != nil {
				return false, err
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
					return false, err
				}
			}
			logger.Printf("round=%d stage=%s", round, stage)
			limit := 20
			if thought != "" {
				limit--
			}
			memory, truncated := s.WorkingWindow(limit)
			history := []schema.Message{system}
			if truncated && len(memory) > 0 && memory[0].Role == schema.RoleAssistant {
				history = append(history, schema.Message{Role: schema.RoleUser, Content: "[Earlier context omitted]"})
			}
			history = append(history, memory...)
			if thought != "" {
				history = append(history, schema.Message{Role: schema.RoleAssistant, Content: thought})
			}
			reply, err = e.generate(ctx, stage, compactor, history, definitions)
			if err != nil {
				return false, err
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
			if output, ok := reporter.(interface{ Err() error }); ok {
				if err := output.Err(); err != nil {
					return false, err
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if len(reply.ToolCalls) == 0 {
			logger.Printf("task complete")
			return true, nil
		}
		results, err := executeBatch(ctx, registry, logger, reporter, labels, reply.ToolCalls, maxToolCalls-calls)
		if err != nil {
			return false, err
		}
		calls += len(results)
		group := observationGroup(record, results)
		s.Append(group...)
		for i, result := range results {
			if reminder := reminders.CheckAndInject(record.ToolCalls[i], result); reminder != nil {
				s.Append(*reminder)
			}
		}
		return false, nil
	}
	for round := 1; ; round++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if round > maxTurns {
			return fmt.Errorf("%w (%d)", ErrTurnLimit, maxTurns)
		}
		done, err := runTurn(round)
		if done || err != nil {
			return err
		}
	}
}

func (e *AgentEngine) generate(ctx context.Context, stage string, compactor *session.Compactor, history []schema.Message, definitions []schema.ToolDefinition) (reply *schema.Message, err error) {
	history = compactor.Compact(history)
	parent := observability.CurrentSpan(ctx)
	if parent != nil && stage != "Subagent" {
		parent.AddAttribute("context_message_count", len(history))
	}
	if size := session.EstimateBytes(history); size > compactor.MaxChars {
		return nil, fmt.Errorf("%s request byte budget exceeded (estimated=%d, limit=%d)", stage, size, compactor.MaxChars)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if parent != nil {
		var span *observability.Span
		ctx, span = observability.StartSpan(ctx, "LLM."+stage)
		span.AddAttribute("context_message_count", len(history))
		defer func() { span.EndSpan(observability.Status(err)) }()
	}
	reply, err = e.provider.Generate(ctx, history, definitions)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", stage, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reply == nil {
		return nil, fmt.Errorf("%s: provider returned nil reply", stage)
	}
	if reply.Role != schema.RoleAssistant {
		return nil, fmt.Errorf("%s: expected assistant reply, got %q", stage, reply.Role)
	}
	return reply, nil
}

func observationGroup(record schema.Message, results []schema.ToolResult) []schema.Message {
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
	return group
}

func executeBatch(ctx context.Context, registry tools.Registry, logger *log.Logger, reporter tools.SubagentReporter, labels map[string]string, batch []schema.ToolCall, remaining int) ([]schema.ToolResult, error) {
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

// RunSub borrows the host's read-only registry. No session or planning stage
// participates in this action loop.
func (e *AgentEngine) RunSub(ctx context.Context, taskPrompt string, child tools.Registry, reporter tools.SubagentReporter) (string, error) {
	if e == nil || e.provider == nil || child == nil || strings.TrimSpace(taskPrompt) == "" {
		return "", errors.New("invalid subagent configuration or task")
	}
	history := []schema.Message{
		{
			Role: schema.RoleSystem,
			Content: `你是一个专门负责深度探索的探路者 (Explorer Subagent)。
你的任务是根据主架构师的指令，在当前工作区内仔细阅读代码、查阅日志，搜集足够的信息。

【核心纪律】
1. 你必须、且只能依靠内置工具（如 bash 的 find/grep，或 read_file）去寻找答案。绝对不允许凭空捏造或猜测！
2. 如果你没有找到确切的答案，你必须继续使用工具深入搜索。
3. 当且仅当你找到了确切的线索后，停止调用工具，直接输出一段纯文本作为你的终极汇报。主架构师会根据你的汇报来做下一步决策。`,
		},
		{Role: schema.RoleUser, Content: taskPrompt},
	}
	compactor := session.NewCompactor(e.MaxRequestBytes, 6)
	logger := log.New(io.Discard, "", 0)
	if reporter != nil {
		reporter = subProgress{reporter}
	}
	labels := map[string]string{"read_file": "read_file"}
	const rounds = 10
	for range rounds {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		defs := child.GetAvailableTools()
		for _, def := range defs {
			if def.Name != "read_file" {
				return "", errors.New("unexpected subagent capability")
			}
		}
		reply, err := e.generate(ctx, "Subagent", compactor, history, defs)
		if err != nil {
			return "", err
		}
		if len(reply.ToolCalls) == 0 {
			return reply.Content, nil
		}
		results, err := executeBatch(ctx, child, logger, reporter, labels, reply.ToolCalls, maxToolCalls)
		if err != nil {
			return "", err
		}
		history = append(history, observationGroup(*reply, results)...)
	}
	return "", fmt.Errorf("subagent: %w (%d)", ErrTurnLimit, rounds)
}

type subProgress struct{ sink tools.SubagentReporter }

func (p subProgress) OnToolCall(ctx context.Context, name, _ string) {
	p.sink.OnToolCall(ctx, "[Subagent] "+name, "")
}
func (p subProgress) OnToolResult(ctx context.Context, name, _ string, failed bool) {
	p.sink.OnToolResult(ctx, "[Subagent] "+name, "", failed)
}
