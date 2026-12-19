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

func TestAnthropicRoundTrip(t *testing.T) {
	testAnthropicRoundTrip(t, false)
}

func testAnthropicRoundTrip(t *testing.T, toolOnly bool) {
	for _, key := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY"} {
		t.Setenv(key, "ambient-fake")
	}
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	input := map[string]any{"type": "object", "properties": map[string]any{"count": map[string]any{"type": "integer", "minimum": int64(9007199254740993)}}, "required": []string{"count"}, "additionalProperties": false}
	calls := []schema.ToolCall{{ID: "A", Name: "count", Arguments: json.RawMessage(`{"count":9007199254740993}`)}, {ID: "B", Name: "count", Arguments: json.RawMessage(`{"count":9007199254740994}`)}}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != "POST" || r.URL.Path != "/anthropic/v1/messages" || r.Header.Get("X-Api-Key") != "explicit-fake" || r.Header.Get("Authorization") != "" || r.Header.Get("Anthropic-Version") != "2023-06-01" {
			t.Error("unexpected method/path/credential/version headers")
		}
		var body map[string]any
		decoder := json.NewDecoder(r.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			t.Error(err)
			return
		}
		check := func(name string, want any) {
			gotJSON, _ := json.Marshal(body[name])
			wantJSON, _ := json.Marshal(want)
			if string(gotJSON) != string(wantJSON) {
				t.Errorf("%s=%s want=%s", name, gotJSON, wantJSON)
			}
		}
		check("model", "test-model")
		check("max_tokens", 4096)
		check("thinking", map[string]any{"type": "disabled"})
		check("system", []any{map[string]any{"type": "text", "text": "system"}})
		messages := []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "question"}}}}
		if requests == 1 {
			check("tools", []any{map[string]any{"name": "count", "description": "count description", "input_schema": input}})
		} else {
			if _, ok := body["tools"]; ok {
				t.Error("empty tools must be omitted")
			}
			blocks := []any{map[string]any{"type": "text", "text": "checking both"}}
			if toolOnly {
				blocks = nil
			}
			for _, call := range calls {
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": call.Arguments})
			}
			results := []any{}
			for i, id := range []string{"A", "B"} {
				results = append(results, map[string]any{"type": "tool_result", "tool_use_id": id, "content": []any{map[string]any{"type": "text", "text": []string{"first", "second"}[i]}}, "is_error": false})
			}
			messages = append(messages, map[string]any{"role": "assistant", "content": blocks}, map[string]any{"role": "user", "content": results})
		}
		check("messages", messages)
		w.Header().Set("Content-Type", "application/json")
		if requests == 1 {
			fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"checking "},{"type":"tool_use","id":"A","name":"count","input":{"count":9007199254740993}},{"type":"thinking","thinking":"private"},{"type":"text","text":"both"},{"type":"tool_use","id":"B","name":"count","input":{"count":9007199254740994}}]}`)
		} else {
			fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"done"}]}`)
		}
	}))
	defer server.Close()
	p := NewAnthropicProvider("explicit-fake", server.URL+"/anthropic", "test-model")
	var _ LLMProvider = p
	history := []schema.Message{{Role: schema.RoleSystem, Content: "system"}, {Role: schema.RoleUser, Content: "question"}}
	reply, err := p.Generate(context.Background(), history, []schema.ToolDefinition{{Name: "count", Description: "count description", InputSchema: input}})
	if err != nil {
		t.Fatal(err)
	}
	if reply == nil || reply.Role != schema.RoleAssistant || reply.Content != "checking both" || !reflect.DeepEqual(reply.ToolCalls, calls) {
		t.Fatalf("reply=%#v", reply)
	}
	if toolOnly {
		reply.Content = ""
	}
	history = append(history, *reply, schema.Message{Role: schema.RoleUser, Content: "first", ToolCallID: "A"}, schema.Message{Role: schema.RoleUser, Content: "second", ToolCallID: "B"})
	final, err := p.Generate(context.Background(), history, nil)
	if err != nil || final == nil || final.Content != "done" || len(final.ToolCalls) != 0 || requests != 2 {
		t.Fatalf("final=%#v err=%v requests=%d", final, err, requests)
	}
}

func TestAnthropicFailures(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
	}{
		{"empty", `{"role":"assistant","content":[]}`, 200},
		{"private only", `{"role":"assistant","content":[{"type":"thinking","thinking":"private"}]}`, 200},
		{"missing ID", `{"role":"assistant","content":[{"type":"tool_use","name":"count","input":{}}]}`, 200},
		{"missing name", `{"role":"assistant","content":[{"type":"tool_use","id":"A","input":{}}]}`, 200},
		{"non-object input", `{"role":"assistant","content":[{"type":"tool_use","id":"A","name":"count","input":42}]}`, 200},
		{"null input", `{"role":"assistant","content":[{"type":"tool_use","id":"A","name":"count","input":null}]}`, 200},
		{"request", `{"type":"error","error":{"type":"invalid_request_error","message":"secret-fake upstream-private"}}`, 400},
		{"malformed", `secret-fake upstream-private`, 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			reply, err := NewAnthropicProvider("secret-fake", server.URL, "model").Generate(context.Background(), []schema.Message{{Role: schema.RoleUser, Content: "question"}}, nil)
			if err == nil || reply != nil {
				t.Fatalf("reply=%#v err=%v", reply, err)
			}
			if !strings.Contains(err.Error(), "Anthropic") || strings.Contains(err.Error(), "secret-fake") || strings.Contains(err.Error(), "upstream-private") {
				t.Fatalf("unsafe or unidentifiable error=%v", err)
			}
		})
	}
}

func TestAnthropicCancellationAndInvalidHistory(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; fmt.Fprint(w, `{}`) }))
	defer server.Close()
	p := NewAnthropicProvider("fake", server.URL, "model")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Generate(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error=%v", err)
	}
	for _, call := range []schema.ToolCall{{ID: "A", Name: "count", Arguments: json.RawMessage(`{`)}, {ID: "A", Name: "count", Arguments: json.RawMessage(`[]`)}, {Name: "count", Arguments: json.RawMessage(`{}`)}, {ID: "A", Arguments: json.RawMessage(`{}`)}} {
		if _, err := p.Generate(context.Background(), []schema.Message{{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{call}}}, nil); err == nil {
			t.Error("invalid history accepted")
		}
	}
	if requests != 0 {
		t.Fatalf("requests=%d", requests)
	}
}

func TestAnthropicRejectsRedirect(t *testing.T) {
	requests, forwardedKey := 0, false
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		forwardedKey = r.Header.Get("X-Api-Key") != ""
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"redirected"}]}`)
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", destination.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		fmt.Fprint(w, "secret-fake upstream-private")
	}))
	defer source.Close()
	reply, err := NewAnthropicProvider("secret-fake", source.URL, "model").Generate(context.Background(), []schema.Message{{Role: schema.RoleUser, Content: "question"}}, nil)
	if requests != 0 || forwardedKey {
		t.Errorf("redirect destination requests=%d credential_present=%t", requests, forwardedKey)
	}
	if reply != nil || err == nil {
		t.Fatal("redirect must return an error without a reply")
	}
	if err.Error() != "Anthropic: request failed" {
		t.Error("redirect error must be a redacted request failure")
	}
}

func TestAnthropicUsage(t *testing.T) {
	checkUsage(t, func(url string) LLMProvider { return NewAnthropicProvider("fake", url, "model") }, `{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"C","name":"date","input":{}}]%s}`, "input_tokens", "output_tokens")
}
