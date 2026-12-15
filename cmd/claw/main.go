package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
	"go.yaml.in/yaml/v3"
)

type mockProvider struct{ actions int }

func (m *mockProvider) Generate(_ context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error) {
	if len(availableTools) == 0 {
		plan := "先回显输入"
		if m.actions > 0 {
			plan = "根据回显结果回答"
		}
		return &schema.Message{Role: schema.RoleAssistant, Content: plan}, nil
	}
	m.actions++
	for i := len(history) - 1; i >= 0; i-- {
		message := history[i]
		if message.Role != schema.RoleUser {
			continue
		}
		if m.actions > 1 {
			if message.ToolCallID == "echo-1" {
				return &schema.Message{Role: schema.RoleAssistant, Content: message.Content}, nil
			}
			continue
		}
		if message.ToolCallID != "" {
			continue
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

type llmConfig struct{ protocol, apiKey, baseURL, model string }

func loadLLMConfig() (llmConfig, error) {
	config := llmConfig{protocol: os.Getenv("LLM_PROTOCOL")}
	if config.protocol == "" {
		return config, nil
	}
	if config.protocol != "openai" && config.protocol != "anthropic" {
		return config, fmt.Errorf("LLM_PROTOCOL must be openai or anthropic")
	}
	const filename = "config.local.yaml"
	data, err := os.ReadFile(filename)
	if err != nil {
		return config, fmt.Errorf("read %s: %w", filename, err)
	}
	var local struct {
		APIKey string `yaml:"LLM_API_KEY"`
	}
	if err := yaml.Unmarshal(data, &local); err != nil {
		// YAML parser errors may include the secret value.
		return config, fmt.Errorf("invalid YAML in %s", filename)
	}
	config.apiKey = strings.TrimSpace(local.APIKey)
	if config.apiKey == "" {
		return config, fmt.Errorf("LLM_API_KEY is required in %s", filename)
	}
	config.baseURL = os.Getenv("LLM_BASE_URL")
	if config.baseURL == "" {
		config.baseURL = "https://api.deepseek.com"
		if config.protocol == "anthropic" {
			config.baseURL += "/anthropic"
		}
	}
	config.model = os.Getenv("LLM_MODEL")
	if config.model == "" {
		config.model = "deepseek-flash"
	}
	return config, nil
}

type weatherRegistry struct{}

func (weatherRegistry) GetAvailableTools() []schema.ToolDefinition {
	return []schema.ToolDefinition{{Name: "get_weather", Description: "返回城市的模拟天气", InputSchema: map[string]any{
		"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []string{"city"},
	}}}
}

func (weatherRegistry) Execute(_ context.Context, call schema.ToolCall) schema.ToolResult {
	result := schema.ToolResult{ToolCallID: call.ID, IsError: true, Output: "get_weather requires a nonempty city string"}
	if call.Name != "get_weather" {
		result.Output = "unknown weather tool"
		return result
	}
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(call.Arguments, &arguments); err != nil {
		return result
	}
	var city string
	if err := json.Unmarshal(arguments["city"], &city); err != nil || strings.TrimSpace(city) == "" {
		return result
	}
	result.Output = fmt.Sprintf("%s（模拟）：晴，25°C", city)
	result.IsError = false
	return result
}

func main() {
	fmt.Println("tiny-claw-go 启动")
	workDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	config, err := loadLLMConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var model provider.LLMProvider = &mockProvider{}
	var registry tools.Registry = mockRegistry{}
	input := "你好，tiny-claw-go"
	if config.protocol != "" {
		registry = weatherRegistry{}
		input = "北京今天天气怎么样，适合跑步吗？"
		if config.protocol == "openai" {
			model = provider.NewOpenAIProvider(config.apiKey, config.baseURL, config.model)
		} else {
			model = provider.NewAnthropicProvider(config.apiKey, config.baseURL, config.model)
		}
	}
	if len(os.Args) > 1 {
		input = strings.Join(os.Args[1:], " ")
	}
	claw := engine.NewAgentEngine(model, registry, workDir, config.protocol == "")
	if err := claw.Run(context.Background(), input); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
