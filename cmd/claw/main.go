package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
	"go.yaml.in/yaml/v3"
)

type mockProvider struct {
	actions int
	call    schema.ToolCall
	start   int
}

func (m *mockProvider) Generate(_ context.Context, history []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
	reply := &schema.Message{Role: schema.RoleAssistant}
	if len(defs) == 0 {
		reply.Content = "使用工具获取结果"
		if m.actions > 0 {
			reply.Content = "根据工具结果回答"
		}
		return reply, nil
	}
	m.actions++
	if m.actions == 1 {
		m.start = len(history)
		if defs[0].Name == "read_file" {
			m.call = schema.ToolCall{ID: "read-1", Name: "read_file", Arguments: json.RawMessage(`{"path":"hello.txt"}`)}
		} else {
			for i := len(history) - 1; i >= 0; i-- {
				msg := history[i]
				if msg.Role == schema.RoleUser && msg.ToolCallID == "" {
					args, err := json.Marshal(map[string]string{"text": msg.Content})
					if err != nil {
						return nil, err
					}
					m.call = schema.ToolCall{ID: "echo-1", Name: "echo", Arguments: args}
					break
				}
			}
			if m.call.ID == "" {
				return nil, errors.New("mock provider requires a user message")
			}
		}
		reply.ToolCalls = []schema.ToolCall{m.call}
		return reply, nil
	}
	// Ignore observations from before this action, even if the ID is reused.
	if m.start >= len(history) {
		return nil, errors.New("missing tool action")
	}
	action := history[m.start]
	if action.Role != schema.RoleAssistant || len(action.ToolCalls) != 1 {
		return nil, errors.New("missing tool action")
	}
	call := action.ToolCalls[0]
	if call.ID != m.call.ID || call.Name != m.call.Name {
		return nil, errors.New("unexpected tool action")
	}
	for _, msg := range history[m.start+1:] {
		if msg.Role == schema.RoleUser && msg.ToolCallID == call.ID {
			reply.Content = msg.Content
			return reply, nil
		}
	}
	return nil, errors.New("missing tool observation")
}

func stringArgument(raw json.RawMessage, key string) (string, error) {
	var args map[string]json.RawMessage
	var value *string
	if json.Unmarshal(raw, &args) != nil || json.Unmarshal(args[key], &value) != nil || value == nil {
		return "", fmt.Errorf("expected string %s", key)
	}
	return *value, nil
}

func stringSchema(key string) map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{key: map[string]any{"type": "string"}}, "required": []string{key}}
}

type echoTool struct{}

func (echoTool) Name() string { return "echo" }

func (e echoTool) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: e.Name(), Description: "返回输入的文本", InputSchema: stringSchema("text")}
}

func (echoTool) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	return stringArgument(raw, "text")
}

type weatherTool struct{}

func (weatherTool) Name() string { return "get_weather" }

func (w weatherTool) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: w.Name(), Description: "返回城市的模拟天气", InputSchema: stringSchema("city")}
}

func (weatherTool) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	city, err := stringArgument(raw, "city")
	if err != nil || strings.TrimSpace(city) == "" {
		return "", fmt.Errorf("missing city")
	}
	return city + "（模拟）：晴，25°C", nil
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

// Keep filesystem operations local to one run so failures can be exercised
// without changing process-wide state.
type demoFS struct {
	mkdir  func() (string, error)
	create func(string) (io.WriteCloser, error)
	open   func(string) (*tools.ReadFileTool, error)
	remove func(string) error
}

func demoFiles() demoFS {
	return demoFS{
		mkdir: func() (string, error) { return os.MkdirTemp("", "tiny-claw-") },
		create: func(path string) (io.WriteCloser, error) {
			return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		},
		open:   tools.NewReadFileTool,
		remove: os.RemoveAll,
	}
}

func withDemo(fs demoFS, run func(string, tools.Registry) error) (err error) {
	dir, err := fs.mkdir()
	if err != nil {
		return errors.New("cannot create demo workspace")
	}
	defer func() {
		if fs.remove(dir) != nil {
			err = errors.Join(err, errors.New("cannot remove demo workspace"))
		}
	}()
	f, err := fs.create(filepath.Join(dir, "hello.txt"))
	if err != nil {
		return errors.New("cannot create sample")
	}
	var marker [16]byte
	rand.Read(marker[:])
	_, writeErr := fmt.Fprintf(f, "hello-%x", marker)
	if closeErr := f.Close(); writeErr != nil || closeErr != nil {
		return errors.New("cannot save sample")
	}
	reader, err := fs.open(dir)
	if err != nil {
		return errors.New("cannot open demo workspace")
	}
	defer func() {
		if reader.Close() != nil {
			err = errors.Join(err, errors.New("cannot close demo workspace"))
		}
	}()
	registry := tools.NewRegistry()
	registry.Register(reader)
	return run(dir, registry)
}

func run(ctx context.Context, args []string) error {
	config, err := loadLLMConfig()
	if err != nil {
		return err
	}
	if config.protocol == "" && len(args) == 0 {
		return withDemo(demoFiles(), func(dir string, r tools.Registry) error {
			return engine.NewAgentEngine(&mockProvider{}, r, dir, true).Run(ctx, "读取 hello.txt 并返回内容")
		})
	}
	dir, err := os.Getwd()
	if err != nil {
		return errors.New("cannot locate working directory")
	}
	input := strings.Join(args, " ")
	registry := tools.NewRegistry()
	var model provider.LLMProvider
	switch config.protocol {
	case "":
		registry.Register(echoTool{})
		model = &mockProvider{}
	case "openai":
		model = provider.NewOpenAIProvider(config.apiKey, config.baseURL, config.model)
	case "anthropic":
		model = provider.NewAnthropicProvider(config.apiKey, config.baseURL, config.model)
	}
	if config.protocol != "" {
		registry.Register(weatherTool{})
		if len(args) == 0 {
			input = "北京今天天气怎么样，适合跑步吗？"
		}
	}
	return engine.NewAgentEngine(model, registry, dir, config.protocol == "").Run(ctx, input)
}

func main() {
	fmt.Println("tiny-claw-go 启动")
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
