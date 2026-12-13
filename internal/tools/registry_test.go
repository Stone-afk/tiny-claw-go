package tools

import (
	"context"
	"reflect"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type stubRegistry struct{ definitions []schema.ToolDefinition }

func (r stubRegistry) GetAvailableTools() []schema.ToolDefinition { return r.definitions }
func (stubRegistry) Execute(_ context.Context, call schema.ToolCall) schema.ToolResult {
	if call.Name == "fail" {
		return schema.ToolResult{ToolCallID: call.ID, Output: "raw error", IsError: true}
	}
	return schema.ToolResult{ToolCallID: call.ID, Output: "raw output"}
}

func TestRegistryContract(t *testing.T) {
	definitions := []schema.ToolDefinition{{Name: "echo", Description: "echo input", InputSchema: map[string]any{"type": "object"}}}
	var registry Registry = stubRegistry{definitions: definitions}
	if got := registry.GetAvailableTools(); !reflect.DeepEqual(got, definitions) {
		t.Fatalf("definitions = %#v", got)
	}
	for _, tt := range []struct {
		call schema.ToolCall
		want schema.ToolResult
	}{
		{schema.ToolCall{ID: "A", Name: "fail"}, schema.ToolResult{ToolCallID: "A", Output: "raw error", IsError: true}},
		{schema.ToolCall{ID: "B", Name: "echo"}, schema.ToolResult{ToolCallID: "B", Output: "raw output"}},
	} {
		if got := registry.Execute(context.Background(), tt.call); got != tt.want {
			t.Fatalf("Execute(%s) = %#v, want %#v", tt.call.ID, got, tt.want)
		}
	}
}
