package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/schema"
)

// BaseTool implementations return fresh definitions and borrow arguments read-only.
type BaseTool interface {
	Name() string
	Definition() schema.ToolDefinition
	Execute(context.Context, json.RawMessage) (string, error)
}

// MiddlewareFunc returns a user-visible, non-sensitive reason on denial.
type MiddlewareFunc func(ctx context.Context, call schema.ToolCall) (allowed bool, reason string)

// Register replaces by name. The caller retains ownership of every tool.
type Registry interface {
	Register(BaseTool)
	// Use appends a check during setup, before concurrent use.
	Use(MiddlewareFunc)
	GetAvailableTools() []schema.ToolDefinition
	Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult
}

// Finish registration before Run. Concurrent read_file calls share this map read-only.
type registry struct {
	tools  map[string]BaseTool
	checks []MiddlewareFunc
}

func (r *registry) Use(check MiddlewareFunc) { r.checks = append(r.checks, check) }

func NewRegistry() Registry { return &registry{tools: make(map[string]BaseTool)} }

func (r *registry) Register(tool BaseTool) {
	name := tool.Name()
	if _, ok := r.tools[name]; ok {
		log.Print("replacing registered tool")
	}
	r.tools[name] = tool
}

func (r *registry) GetAvailableTools() []schema.ToolDefinition {
	defs := make([]schema.ToolDefinition, 0, len(r.tools))
	for name, tool := range r.tools {
		d := tool.Definition()
		d.Name = name
		defs = append(defs, d)
	}
	return defs
}

func (r *registry) Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult {
	result := schema.ToolResult{ToolCallID: call.ID, IsError: true, Output: "unknown tool"}
	tool, ok := r.tools[call.Name]
	status := "error"
	var span *observability.Span
	if observability.CurrentSpan(ctx) != nil {
		ctx, span = observability.StartSpan(ctx, "Tool.Execute")
		defer func() { span.EndSpan(status) }()
		name := "unknown"
		if ok {
			name = call.Name
		}
		span.AddAttribute("tool_name", name)
		span.AddAttribute("call_id", observability.IDTag(call.ID))
		span.AddAttribute("args_summary", map[string]int{"bytes": len(call.Arguments)})
	}
	if !ok {
		return result
	}
	if len(r.checks) > 0 {
		call.Arguments = bytes.Clone(call.Arguments)
		for _, check := range r.checks {
			snapshot := call
			snapshot.Arguments = bytes.Clone(call.Arguments)
			if allowed, reason := check(ctx, snapshot); !allowed {
				status = "intercepted"
				if span != nil {
					span.AddAttribute("intercepted", true)
				}
				if strings.TrimSpace(reason) == "" {
					reason = "tool denied"
				}
				result.Output = reason
				return result
			}
		}
	}
	if err := ctx.Err(); err != nil {
		status = "cancelled"
		result.Output = err.Error()
		return result
	}
	out, err := tool.Execute(ctx, call.Arguments)
	status = observability.Status(err)
	if ctx.Err() != nil {
		status = "cancelled"
	}
	if err != nil {
		result.Output = "tool execution failed"
		switch call.Name {
		case "read_file":
			if err == errMissing || err == errDenied {
				result.Output = err.Error()
			}
		case "bash":
			if failure, ok := err.(*BashError); ok && (failure.Kind == "exit" || failure.Kind == "timeout") {
				result.Output = failure.Error()
				if failure.diagnostic != "" {
					result.Output += "\n" + failure.diagnostic
				}
			}
		case "edit_file":
			switch err {
			case errAmbiguous:
				result.Output = "请补充上下文"
			case errNoMatch:
				result.Output = "请重新读取文件"
			}
		}
		return result
	}
	result.Output, result.IsError = out, false
	return result
}
