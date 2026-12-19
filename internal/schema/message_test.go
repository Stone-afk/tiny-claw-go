package schema

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMessageJSONRoundTrip(t *testing.T) {
	want := Message{Role: RoleAssistant, Content: "正在处理", ToolCalls: []ToolCall{
		{ID: "A", Name: "echo", Arguments: json.RawMessage(`{"text":"first"}`)},
		{ID: "B", Name: "echo", Arguments: json.RawMessage(`{"nested":{"items":[1,"two",true]}}`)},
	}}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	expected := `{"role":"assistant","content":"正在处理","tool_calls":[{"id":"A","name":"echo","arguments":{"text":"first"}},{"id":"B","name":"echo","arguments":{"nested":{"items":[1,"two",true]}}}]}`
	var expectedWire map[string]any
	if err := json.Unmarshal([]byte(expected), &expectedWire); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wire, expectedWire) {
		t.Fatalf("wire = %s", data)
	}
	var got Message
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %#v, want %#v", got, want)
	}
}

func TestProtocolJSONFields(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value any
		want  string
	}{
		{"system", Message{Role: RoleSystem}, `{"role":"system","content":""}`},
		{"empty calls", Message{Role: RoleAssistant, ToolCalls: []ToolCall{}}, `{"role":"assistant","content":""}`},
		{"observation", Message{Role: RoleUser, Content: "raw output", ToolCallID: "A"}, `{"role":"user","content":"raw output","tool_call_id":"A"}`},
		{"result", ToolResult{ToolCallID: "A", Output: "error", IsError: true}, `{"tool_call_id":"A","output":"error","is_error":true}`},
		{"success", ToolResult{ToolCallID: "B"}, `{"tool_call_id":"B","output":"","is_error":false}`},
		{"definition", ToolDefinition{Name: "echo", Description: "echo input", InputSchema: map[string]any{"type": "object"}}, `{"name":"echo","description":"echo input","input_schema":{"type":"object"}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != tt.want {
				t.Fatalf("JSON = %s, want %s", data, tt.want)
			}
		})
	}
}

func TestUsageRoundTrip(t *testing.T) {
	want := Message{Role: RoleAssistant, Content: "checking", ToolCalls: []ToolCall{{ID: "A", Name: "date", Arguments: json.RawMessage("{}")}}, Usage: &Usage{PromptTokens: 12, CompletionTokens: 3}}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got Message
	if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(string(data), got, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields["usage"] == nil {
		t.Fatal(string(data), err)
	}
}
