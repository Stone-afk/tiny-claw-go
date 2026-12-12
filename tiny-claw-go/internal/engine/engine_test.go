package engine

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type providerFunc func([]schema.Message, []schema.ToolDefinition) (schema.Message, error)

func (f providerFunc) Respond(_ context.Context, history []schema.Message, defs []schema.ToolDefinition) (schema.Message, error) {
	return f(history, defs)
}

func TestToolResultReturnsToProvider(t *testing.T) {
	call := schema.Message{Role: schema.RoleAssistant, ToolCall: &schema.ToolCall{ID: "1", Name: "upper", Input: "hello"}}
	user := schema.Message{Role: schema.RoleUser, Content: "say hello"}
	result := schema.Message{Role: schema.RoleTool, Content: "HELLO", ToolCallID: "1"}
	engine := Engine{
		Tools: tools.Registry{"upper": {
			Description: "uppercase text",
			Run: func(_ context.Context, input string) (string, error) {
				return strings.ToUpper(input), nil
			},
		}},
		Provider: providerFunc(func(history []schema.Message, defs []schema.ToolDefinition) (schema.Message, error) {
			if !reflect.DeepEqual(defs, []schema.ToolDefinition{{Name: "upper", Description: "uppercase text"}}) {
				t.Fatalf("unexpected tool definitions: %+v", defs)
			}
			if reflect.DeepEqual(history, []schema.Message{user}) {
				return call, nil
			}
			if !reflect.DeepEqual(history, []schema.Message{user, call, result}) {
				t.Fatalf("unexpected history: %+v", history)
			}
			return schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
		}),
	}
	got, err := engine.Run(context.Background(), user.Content)
	if err != nil || got != "done" {
		t.Fatalf("Run() = %q, %v", got, err)
	}
}

func TestToolCallLimitStopsExecution(t *testing.T) {
	executed := 0
	engine := Engine{
		Provider: providerFunc(func(_ []schema.Message, _ []schema.ToolDefinition) (schema.Message, error) {
			return schema.Message{Role: schema.RoleAssistant, ToolCall: &schema.ToolCall{ID: "retry", Name: "repeat"}}, nil
		}),
		Tools: tools.Registry{"repeat": {Run: func(context.Context, string) (string, error) {
			executed++
			if executed > maxToolCalls {
				t.Fatal("executed a tool after reaching the limit")
			}
			return "", nil
		}}},
	}
	_, err := engine.Run(context.Background(), "repeat")
	if err == nil || executed != maxToolCalls {
		t.Fatalf("executed %d times, error = %v", executed, err)
	}
}
