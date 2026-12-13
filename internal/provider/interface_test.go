package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type recordingProvider struct {
	history []schema.Message
	tools   []schema.ToolDefinition
	reply   *schema.Message
}

func (p *recordingProvider) Generate(_ context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error) {
	p.history, p.tools = history, availableTools
	return p.reply, nil
}

func TestGenerateContract(t *testing.T) {
	history := []schema.Message{{Role: schema.RoleSystem, Content: "system"}, {Role: schema.RoleUser, Content: "hello"}}
	definitions := []schema.ToolDefinition{{Name: "echo", Description: "echo input", InputSchema: map[string]any{"type": "object"}}}
	reply := &schema.Message{Role: schema.RoleAssistant, Content: "hello"}
	mock := &recordingProvider{reply: reply}
	var provider LLMProvider = mock
	got, err := provider.Generate(context.Background(), history, definitions)
	if err != nil || got != reply {
		t.Fatalf("Generate = %v, %v", got, err)
	}
	if !reflect.DeepEqual(mock.history, history) || !reflect.DeepEqual(mock.tools, definitions) {
		t.Fatalf("received history/tools = %#v / %#v", mock.history, mock.tools)
	}
}
