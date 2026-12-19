package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
	"github.com/stone/tiny-claw-go/internal/schema"
)

type OpenAIProvider struct {
	service openai.ChatCompletionService
	model   string
}

func NewOpenAIProvider(apiKey, baseURL, model string) *OpenAIProvider {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &OpenAIProvider{service: openai.NewChatCompletionService(option.WithHTTPClient(client), option.WithAPIKey(apiKey), option.WithBaseURL(baseURL), option.WithMaxRetries(0)), model: model}
}

func (p *OpenAIProvider) Generate(ctx context.Context, history []schema.Message, availableTools []schema.ToolDefinition) (*schema.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("OpenAI: %w", err)
	}
	params := openai.ChatCompletionNewParams{Model: p.model}
	for _, message := range history {
		var converted openai.ChatCompletionMessageParamUnion
		switch {
		case message.ToolCallID != "":
			converted = openai.ToolMessage(message.Content, message.ToolCallID)
		case message.Role == schema.RoleSystem:
			converted = openai.SystemMessage(message.Content)
		case message.Role == schema.RoleUser:
			converted = openai.UserMessage(message.Content)
		case message.Role == schema.RoleAssistant:
			converted = openai.AssistantMessage(message.Content)
			for _, call := range message.ToolCalls {
				if call.ID == "" || call.Name == "" || !json.Valid(call.Arguments) {
					return nil, fmt.Errorf("OpenAI: invalid history tool call")
				}
				converted.OfAssistant.ToolCalls = append(converted.OfAssistant.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{ID: call.ID, Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{Name: call.Name, Arguments: string(call.Arguments)}}})
			}
		default:
			return nil, fmt.Errorf("OpenAI: unsupported history role")
		}
		params.Messages = append(params.Messages, converted)
	}
	for _, tool := range availableTools {
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("OpenAI: invalid tool schema")
		}
		var parameters map[string]json.RawMessage
		if err := json.Unmarshal(raw, &parameters); err != nil || parameters == nil {
			return nil, fmt.Errorf("OpenAI: invalid tool schema")
		}
		function := shared.FunctionDefinitionParam{Name: tool.Name, Description: openai.String(tool.Description)}
		function.SetExtraFields(map[string]any{"parameters": json.RawMessage(raw)})
		params.Tools = append(params.Tools, openai.ChatCompletionToolUnionParam{OfFunction: &openai.ChatCompletionFunctionToolParam{Function: function}})
	}
	response, err := p.service.New(ctx, params, option.WithJSONSet("thinking", map[string]string{"type": "disabled"}))
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("OpenAI: %w", ctx.Err())
		}
		// SDK errors can contain upstream bodies and credentials.
		return nil, fmt.Errorf("OpenAI: request failed")
	}
	if len(response.Choices) == 0 {
		return nil, fmt.Errorf("OpenAI: empty choices")
	}
	message := response.Choices[0].Message
	if message.Role != "assistant" {
		return nil, fmt.Errorf("OpenAI: invalid response role")
	}
	reply := &schema.Message{Role: schema.RoleAssistant, Content: message.Content}
	for _, call := range message.ToolCalls {
		if call.Type != "function" || call.ID == "" || call.Function.Name == "" || !json.Valid([]byte(call.Function.Arguments)) {
			return nil, fmt.Errorf("OpenAI: invalid response tool call")
		}
		reply.ToolCalls = append(reply.ToolCalls, schema.ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: json.RawMessage(call.Function.Arguments)})
	}
	if reply.Content == "" && len(reply.ToolCalls) == 0 {
		return nil, fmt.Errorf("OpenAI: empty response")
	}
	reply.Usage = schema.NewUsage(response.Usage.PromptTokens, response.Usage.CompletionTokens)
	return reply, nil
}
