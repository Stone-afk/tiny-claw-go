package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestOpenAIRoundTrip(t *testing.T) {
	testOpenAIRoundTrip(t, false)
}

func testOpenAIRoundTrip(t *testing.T, toolOnly bool) {
	for _, key := range []string{"OPENAI_API_KEY", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID", "ANTHROPIC_API_KEY"} {
		t.Setenv(key, "ambient-fake")
	}
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:1")
	input := map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}, "count": map[string]any{"type": "integer", "minimum": int64(9007199254740993)}}, "required": []any{"city"}, "additionalProperties": false}
	calls := []schema.ToolCall{{ID: "A", Name: "weather", Arguments: json.RawMessage(`{"city":"北京"}`)}, {ID: "B", Name: "weather", Arguments: json.RawMessage(`{"city":"台北"}`)}}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != "POST" || r.URL.Path != "/prefix/chat/completions" || r.Header.Get("Authorization") != "Bearer explicit-fake" || r.Header.Get("OpenAI-Organization") != "" || r.Header.Get("OpenAI-Project") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Errorf("unexpected method/path/credential headers")
		}
		var body map[string]any
		decoder := json.NewDecoder(r.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body["model"] != "test-model" || !reflect.DeepEqual(body["thinking"], map[string]any{"type": "disabled"}) {
			t.Errorf("model/thinking=%v", body)
		}
		messages := []any{map[string]any{"role": "system", "content": "system"}, map[string]any{"role": "user", "content": "question"}}
		if requests == 1 {
			wantTools := []any{map[string]any{"type": "function", "function": map[string]any{"name": "weather", "description": "weather description", "parameters": input}}}
			gotJSON, _ := json.Marshal(body["tools"])
			wantJSON, _ := json.Marshal(wantTools)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("tools=%s want=%s", gotJSON, wantJSON)
			}
		} else {
			if _, ok := body["tools"]; ok {
				t.Error("empty tools must be omitted")
			}
			text := "checking"
			if toolOnly {
				text = ""
			}
			wireCalls := []any{}
			for _, call := range calls {
				wireCalls = append(wireCalls, map[string]any{"id": call.ID, "type": "function", "function": map[string]any{"name": call.Name, "arguments": string(call.Arguments)}})
			}
			messages = append(messages, map[string]any{"role": "assistant", "content": text, "tool_calls": wireCalls}, map[string]any{"role": "tool", "content": "sun", "tool_call_id": "A"}, map[string]any{"role": "tool", "content": "rain", "tool_call_id": "B"})
		}
		if !reflect.DeepEqual(body["messages"], messages) {
			t.Errorf("messages=%#v want=%#v", body["messages"], messages)
		}
		w.Header().Set("Content-Type", "application/json")
		if requests == 1 {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"checking","reasoning_content":"private","tool_calls":[{"id":"A","type":"function","function":{"name":"weather","arguments":"{\"city\":\"北京\"}"}},{"id":"B","type":"function","function":{"name":"weather","arguments":"{\"city\":\"台北\"}"}}]}}]}`)
		} else {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"done"}}]}`)
		}
	}))
	defer server.Close()
	p := NewOpenAIProvider("explicit-fake", server.URL+"/prefix", "test-model")
	var _ LLMProvider = p
	history := []schema.Message{{Role: schema.RoleSystem, Content: "system"}, {Role: schema.RoleUser, Content: "question"}}
	reply, err := p.Generate(context.Background(), history, []schema.ToolDefinition{{Name: "weather", Description: "weather description", InputSchema: input}})
	if err != nil {
		t.Fatal(err)
	}
	if reply == nil || reply.Role != schema.RoleAssistant || reply.Content != "checking" || !reflect.DeepEqual(reply.ToolCalls, calls) {
		t.Fatalf("reply=%#v", reply)
	}
	if toolOnly {
		reply.Content = ""
	}
	history = append(history, *reply, schema.Message{Role: schema.RoleUser, Content: "sun", ToolCallID: "A"}, schema.Message{Role: schema.RoleUser, Content: "rain", ToolCallID: "B"})
	final, err := p.Generate(context.Background(), history, nil)
	if err != nil || final == nil || final.Content != "done" || len(final.ToolCalls) != 0 || requests != 2 {
		t.Fatalf("final=%#v err=%v requests=%d", final, err, requests)
	}
}

func TestOpenAIFailures(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
	}{
		{"choices", `{"choices":[]}`, 200},
		{"empty", `{"choices":[{"message":{"role":"assistant","content":""}}]}`, 200},
		{"invalid JSON", `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"A","type":"function","function":{"name":"weather","arguments":"{"}}]}}]}`, 200},
		{"missing ID", `{"choices":[{"message":{"role":"assistant","tool_calls":[{"type":"function","function":{"name":"weather","arguments":"{}"}}]}}]}`, 200},
		{"missing name", `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"A","type":"function","function":{"arguments":"{}"}}]}}]}`, 200},
		{"request", `{"error":{"message":"secret-fake upstream-private","type":"bad_request"}}`, 400},
		{"malformed response", `upstream-private secret-fake`, 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			reply, err := NewOpenAIProvider("secret-fake", server.URL, "model").Generate(context.Background(), []schema.Message{{Role: schema.RoleUser, Content: "question"}}, nil)
			if err == nil || reply != nil {
				t.Fatalf("reply=%#v err=%v", reply, err)
			}
			if !strings.Contains(err.Error(), "OpenAI") || strings.Contains(err.Error(), "secret-fake") || strings.Contains(err.Error(), "upstream-private") {
				t.Fatalf("unsafe or unidentifiable error=%v", err)
			}
		})
	}
}

func TestOpenAICancellationAndInvalidHistory(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; fmt.Fprint(w, `{}`) }))
	defer server.Close()
	p := NewOpenAIProvider("fake", server.URL, "model")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Generate(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error=%v", err)
	}
	for _, call := range []schema.ToolCall{{ID: "A", Name: "weather", Arguments: json.RawMessage(`{`)}, {Name: "weather", Arguments: json.RawMessage(`{}`)}, {ID: "A", Arguments: json.RawMessage(`{}`)}} {
		if _, err := p.Generate(context.Background(), []schema.Message{{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{call}}}, nil); err == nil {
			t.Error("invalid history accepted")
		}
	}
	if requests != 0 {
		t.Fatalf("requests=%d", requests)
	}
}

func TestOpenAIRejectsRedirect(t *testing.T) {
	requests, forwardedKey := 0, false
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		forwardedKey = r.Header.Get("Authorization") != ""
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"redirected"}}]}`)
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", destination.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		fmt.Fprint(w, "secret-fake upstream-private")
	}))
	defer source.Close()
	reply, err := NewOpenAIProvider("secret-fake", source.URL, "model").Generate(context.Background(), []schema.Message{{Role: schema.RoleUser, Content: "question"}}, nil)
	if requests != 0 || forwardedKey {
		t.Errorf("redirect destination requests=%d credential_present=%t", requests, forwardedKey)
	}
	if reply != nil || err == nil {
		t.Fatal("redirect must return an error without a reply")
	}
	if err.Error() != "OpenAI: request failed" {
		t.Error("redirect error must be a redacted request failure")
	}
}

func TestAssistantToolOnly(t *testing.T) {
	t.Run("OpenAI", func(t *testing.T) { testOpenAIRoundTrip(t, true) })
	t.Run("Anthropic", func(t *testing.T) { testAnthropicRoundTrip(t, true) })
}

func checkUsage(t *testing.T, newProvider func(string) LLMProvider, fixture, input, output string) {
	for _, tt := range []struct {
		name    string
		in, out int64
		want    *schema.Usage
	}{
		{"both", 11, 3, &schema.Usage{PromptTokens: 11, CompletionTokens: 3}},
		{"input", 7, 0, &schema.Usage{PromptTokens: 7}},
		{"output", 0, 2, &schema.Usage{CompletionTokens: 2}},
		{"missing", 0, 0, nil}, {"zero", 0, 0, nil}, {"negative", -1, 5, nil}, {"negative output", 3, -2, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.Contains(string(body), `"usage"`) {
					t.Error("invalid request or usage echoed", err)
				}
				w.Header().Set("Content-Type", "application/json")
				usage := ""
				if tt.name != "missing" {
					usage = fmt.Sprintf(`,"usage":{%q:%d,%q:%d}`, input, tt.in, output, tt.out)
				}
				fmt.Fprintf(w, fixture, usage)
			}))
			defer server.Close()
			msg, err := newProvider(server.URL).Generate(t.Context(), []schema.Message{{Role: schema.RoleAssistant, Content: "old", Usage: &schema.Usage{PromptTokens: 99}}, {Role: schema.RoleUser, Content: "time"}}, nil)
			if err != nil || msg == nil || msg.Content != "ok" || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].ID != "C" || !reflect.DeepEqual(msg.Usage, tt.want) {
				t.Fatal(msg, err)
			}
		})
	}
}

func TestOpenAIUsage(t *testing.T) {
	checkUsage(t, func(url string) LLMProvider { return NewOpenAIProvider("fake", url, "model") }, `{"choices":[{"message":{"role":"assistant","content":"ok","tool_calls":[{"id":"C","type":"function","function":{"name":"date","arguments":"{}"}}]}}]%s}`, "prompt_tokens", "completion_tokens")
}
