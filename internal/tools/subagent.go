package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type AgentRunner interface {
	RunSub(ctx context.Context, taskPrompt string, childRegistry Registry, reporter SubagentReporter) (string, error)
}

// SubagentReporter may receive overlapping callbacks for parallel reads.
type SubagentReporter interface {
	OnToolCall(ctx context.Context, name, args string)
	OnToolResult(ctx context.Context, name, result string, isError bool)
}

type SubagentTool struct {
	runner   AgentRunner
	child    Registry
	reporter SubagentReporter
}

func NewSubagentTool(runner AgentRunner, child Registry, reporter SubagentReporter) *SubagentTool {
	return &SubagentTool{runner, child, reporter}
}
func (*SubagentTool) Name() string { return "spawn_subagent" }
func (t *SubagentTool) Definition() schema.ToolDefinition {
	return stringDefinition(t.Name(), "委派只读调查，返回带证据路径的摘要", "task_prompt")
}
func (t *SubagentTool) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	task := stringFields(raw, "task_prompt")["task_prompt"]
	if strings.TrimSpace(task) == "" {
		return "", errors.New("missing task_prompt")
	}
	if t.runner == nil || t.child == nil {
		return "", errors.New("missing subagent dependency")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	summary, err := t.runner.RunSub(ctx, task, t.child, t.reporter)
	if err != nil {
		return "", err
	}
	return summary, nil
}
