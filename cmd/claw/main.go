package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
)

type mockProvider struct{}

func (mockProvider) Generate(_ context.Context, history []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
	for i := len(history) - 1; i >= 0; i-- {
		message := history[i]
		if message.Role != schema.RoleUser {
			continue
		}
		if message.ToolCallID != "" {
			return &schema.Message{Role: schema.RoleAssistant, Content: message.Content}, nil
		}
		arguments, err := json.Marshal(map[string]string{"text": message.Content})
		if err != nil {
			return nil, fmt.Errorf("encode echo arguments: %w", err)
		}
		return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "echo-1", Name: "echo", Arguments: arguments}}}, nil
	}
	return nil, fmt.Errorf("mock provider requires a user message")
}

type mockRegistry struct{}

func (mockRegistry) GetAvailableTools() []schema.ToolDefinition {
	return []schema.ToolDefinition{{Name: "echo", Description: "返回输入的文本", InputSchema: map[string]any{
		"type":       "object",
		"properties": map[string]any{"text": map[string]any{"type": "string"}},
		"required":   []string{"text"},
	}}}
}

func (mockRegistry) Execute(_ context.Context, call schema.ToolCall) schema.ToolResult {
	result := schema.ToolResult{ToolCallID: call.ID}
	if call.Name != "echo" {
		result.Output = fmt.Sprintf("unknown tool %q", call.Name)
		result.IsError = true
		return result
	}
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(call.Arguments, &arguments); err != nil {
		result.Output = fmt.Sprintf("invalid echo arguments: %v", err)
		result.IsError = true
		return result
	}
	var text *string
	if err := json.Unmarshal(arguments["text"], &text); err != nil || text == nil {
		result.Output = "echo requires a text string"
		result.IsError = true
		return result
	}
	result.Output = *text
	return result
}

func main() {
	fmt.Println("tiny-claw-go 启动")
	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	input := "你好，tiny-claw-go"
	if len(os.Args) > 1 {
		input = strings.Join(os.Args[1:], " ")
	}
	claw := engine.NewAgentEngine(mockProvider{}, mockRegistry{}, workDir)
	if err := claw.Run(context.Background(), input); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
