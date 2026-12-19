package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/stone/tiny-claw-go/internal/schema"
)

type AnthropicProvider struct {
	service anthropic.MessageService
	model   string
}

func NewAnthropicProvider(apiKey, baseURL, model string) *AnthropicProvider {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &AnthropicProvider{service: anthropic.NewMessageService(option.WithHTTPClient(client), option.WithAPIKey(apiKey), option.WithBaseURL(baseURL), option.WithHeader("Anthropic-Version", "2023-06-01"), option.WithMaxRetries(0)), model: model}
}

func anthropicObject(raw []byte) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}

func (p *AnthropicProvider) Generate(ctx context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("Anthropic: %w", err)
	}
	params := anthropic.MessageNewParams{Model: anthropic.Model(p.model), MaxTokens: 4096}
	for i, message := range history {
		if message.ToolCallID != "" {
			result := anthropic.NewToolResultBlock(message.ToolCallID, message.Content, false)
			if i > 0 && history[i-1].ToolCallID != "" {
				last := len(params.Messages) - 1
				params.Messages[last].Content = append(params.Messages[last].Content, result)
			} else {
				params.Messages = append(params.Messages, anthropic.NewUserMessage(result))
			}
			continue
		}
		if message.Role == schema.RoleSystem {
			params.System = append(params.System, anthropic.TextBlockParam{Text: message.Content})
			continue
		}
		blocks := []anthropic.ContentBlockParamUnion{}
		if message.Content != "" || len(message.ToolCalls) == 0 {
			blocks = append(blocks, anthropic.NewTextBlock(message.Content))
		}
		for _, call := range message.ToolCalls {
			if message.Role != schema.RoleAssistant || call.ID == "" || call.Name == "" || !anthropicObject(call.Arguments) {
				return nil, fmt.Errorf("Anthropic: invalid history tool call")
			}
			blocks = append(blocks, anthropic.NewToolUseBlock(call.ID, call.Arguments, call.Name))
		}
		switch message.Role {
		case schema.RoleUser:
			params.Messages = append(params.Messages, anthropic.NewUserMessage(blocks...))
		case schema.RoleAssistant:
			params.Messages = append(params.Messages, anthropic.NewAssistantMessage(blocks...))
		default:
			return nil, fmt.Errorf("Anthropic: unsupported history role")
		}
	}
	for _, tool := range availableTools {
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil || !anthropicObject(raw) {
			return nil, fmt.Errorf("Anthropic: invalid tool schema")
		}
		definition := anthropic.ToolParam{Name: tool.Name, Description: anthropic.String(tool.Description)}
		definition.SetExtraFields(map[string]any{"input_schema": json.RawMessage(raw)})
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{OfTool: &definition})
	}
	response, err := p.service.New(ctx, params, option.WithJSONSet("thinking", map[string]string{"type": "disabled"}))
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("Anthropic: %w", ctx.Err())
		}
		// SDK errors can contain upstream bodies and credentials.
		return nil, fmt.Errorf("Anthropic: request failed")
	}
	if response.Role != "assistant" {
		return nil, fmt.Errorf("Anthropic: invalid response role")
	}
	reply := &schema.Message{Role: schema.RoleAssistant}
	for _, block := range response.Content {
		switch block.Type {
		case "text":
			reply.Content += block.Text
		case "tool_use":
			if block.ID == "" || block.Name == "" || !anthropicObject(block.Input) {
				return nil, fmt.Errorf("Anthropic: invalid response tool call")
			}
			reply.ToolCalls = append(reply.ToolCalls, schema.ToolCall{ID: block.ID, Name: block.Name, Arguments: block.Input})
		}
	}
	if reply.Content == "" && len(reply.ToolCalls) == 0 {
		return nil, fmt.Errorf("Anthropic: empty response")
	}
	reply.Usage = schema.NewUsage(response.Usage.InputTokens, response.Usage.OutputTokens)
	return reply, nil
}
