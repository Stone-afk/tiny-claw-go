package tools

import (
	"context"
	"encoding/json"
	"log"

	"github.com/stone/tiny-claw-go/internal/schema"
)

// BaseTool implementations return fresh definitions and borrow arguments read-only.
type BaseTool interface {
	Name() string
	Definition() schema.ToolDefinition
	Execute(context.Context, json.RawMessage) (string, error)
}

// Register replaces by name. The caller retains ownership of every tool.
type Registry interface {
	Register(BaseTool)
	GetAvailableTools() []schema.ToolDefinition
	Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult
}

// Finish registration before Run. Concurrent read_file calls share this map read-only.
type registry map[string]BaseTool

func NewRegistry() Registry { return make(registry) }

func (r registry) Register(tool BaseTool) {
	name := tool.Name()
	if _, ok := r[name]; ok {
		log.Print("replacing registered tool")
	}
	r[name] = tool
}

func (r registry) GetAvailableTools() []schema.ToolDefinition {
	defs := make([]schema.ToolDefinition, 0, len(r))
	for name, tool := range r {
		d := tool.Definition()
		d.Name = name
		defs = append(defs, d)
	}
	return defs
}

func (r registry) Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult {
	result := schema.ToolResult{ToolCallID: call.ID, IsError: true, Output: "unknown tool"}
	tool, ok := r[call.Name]
	if !ok {
		return result
	}
	out, err := tool.Execute(ctx, call.Arguments)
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
