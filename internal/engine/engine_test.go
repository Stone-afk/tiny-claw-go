package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type providerFunc func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error)

func (f providerFunc) Generate(_ context.Context, history []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
	return f(history, defs)
}

type registryStub struct {
	definitions func() []schema.ToolDefinition
	execute     func(context.Context, schema.ToolCall) schema.ToolResult
}

func (r registryStub) GetAvailableTools() []schema.ToolDefinition {
	if r.definitions != nil {
		return r.definitions()
	}
	return nil
}
func (r registryStub) Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult {
	return r.execute(ctx, call)
}

func TestToolResultReturnsToProvider(t *testing.T) {
	reply := schema.Message{Role: schema.RoleAssistant, Content: "working", ToolCalls: []schema.ToolCall{
		{ID: "A", Name: "echo", Arguments: json.RawMessage(`{"value":1}`)},
		{ID: "B", Name: "echo", Arguments: json.RawMessage(`{"value":2}`)},
	}}
	refreshes, rounds := 0, 0
	var calls []schema.ToolCall
	registry := registryStub{
		definitions: func() []schema.ToolDefinition {
			refreshes++
			if refreshes == 1 {
				return []schema.ToolDefinition{{Name: "first"}}
			}
			return []schema.ToolDefinition{{Name: "second"}}
		},
		execute: func(_ context.Context, call schema.ToolCall) schema.ToolResult {
			calls = append(calls, call)
			if call.ID == "A" {
				return schema.ToolResult{ToolCallID: call.ID, Output: " raw error\n", IsError: true}
			}
			return schema.ToolResult{ToolCallID: call.ID, Output: " raw success\n"}
		},
	}
	var initial []schema.Message
	model := providerFunc(func(history []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		rounds++
		if rounds == 1 {
			if len(history) != 2 || history[0].Role != schema.RoleSystem || history[0].Content == "" || !reflect.DeepEqual(history[1], schema.Message{Role: schema.RoleUser, Content: "prompt"}) {
				t.Fatalf("initial history = %#v", history)
			}
			initial = append([]schema.Message(nil), history...)
			if !reflect.DeepEqual(defs, []schema.ToolDefinition{{Name: "first"}}) {
				t.Fatalf("first tools = %#v", defs)
			}
			return &reply, nil
		}
		want := append(initial, reply, schema.Message{Role: schema.RoleUser, Content: " raw error\n", ToolCallID: "A"}, schema.Message{Role: schema.RoleUser, Content: " raw success\n", ToolCallID: "B"})
		if !reflect.DeepEqual(history, want) {
			t.Fatalf("history = %#v, want %#v", history, want)
		}
		if !reflect.DeepEqual(defs, []schema.ToolDefinition{{Name: "second"}}) {
			t.Fatalf("second tools = %#v", defs)
		}
		return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
	})
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previousStderr := os.Stderr
	os.Stderr = stderrWriter
	defer func() { os.Stderr = previousStderr; stderrReader.Close(); stderrWriter.Close() }()
	e := NewAgentEngine(model, registry, "/work")
	var output bytes.Buffer
	e.output = &output
	if err := e.Run(context.Background(), "prompt"); err != nil {
		t.Fatal(err)
	}
	stderrWriter.Close()
	logs, err := io.ReadAll(stderrReader)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`work_dir="/work"`, "round=1", "round=2", `tool_call_id="A" name="echo" is_error=true`, `tool_call_id="B" name="echo" is_error=false`, "task complete"} {
		if !strings.Contains(string(logs), want) {
			t.Fatalf("missing log %q in %s", want, logs)
		}
	}
	if rounds != 2 || refreshes != 2 || !reflect.DeepEqual(calls, reply.ToolCalls) || output.String() != "working\ndone\n" {
		t.Fatalf("rounds=%d refreshes=%d calls=%#v output=%q", rounds, refreshes, calls, output.String())
	}
}

func TestDirectReplyAndFreshHistory(t *testing.T) {
	rounds := 0
	e := NewAgentEngine(providerFunc(func(history []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		rounds++
		if len(history) != 2 || history[0].Role != schema.RoleSystem || history[1].Content != "" {
			t.Fatalf("history=%#v", history)
		}
		return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
	}), registryStub{execute: func(context.Context, schema.ToolCall) schema.ToolResult {
		t.Fatal("unexpected dispatch")
		return schema.ToolResult{}
	}}, "/work")
	var output bytes.Buffer
	e.output = &output
	for i := 0; i < 2; i++ {
		if err := e.Run(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
	}
	if rounds != 2 || output.String() != "done\ndone\n" {
		t.Fatalf("rounds=%d output=%q", rounds, output.String())
	}
}

func TestInvalidProviderReplies(t *testing.T) {
	cause := errors.New("provider failure")
	for _, tt := range []struct {
		name  string
		reply *schema.Message
		err   error
	}{
		{"error", nil, cause}, {"nil", nil, nil}, {"role", &schema.Message{Role: schema.RoleUser}, nil},
		{"missing ID", &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{Name: "echo"}}}, nil},
		{"missing name", &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "A"}}}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := NewAgentEngine(providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) { return tt.reply, tt.err }), registryStub{execute: func(context.Context, schema.ToolCall) schema.ToolResult {
				t.Fatal("unexpected dispatch")
				return schema.ToolResult{}
			}}, "/work")
			err := e.Run(context.Background(), "prompt")
			if err == nil || tt.err != nil && !errors.Is(err, cause) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestCancellationStopsDispatch(t *testing.T) {
	for _, before := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		executed, generated := 0, 0
		if before {
			cancel()
		}
		e := NewAgentEngine(providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
			generated++
			return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "A", Name: "echo"}, {ID: "B", Name: "echo"}}}, nil
		}), registryStub{execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
			executed++
			cancel()
			return schema.ToolResult{ToolCallID: c.ID}
		}}, "/work")
		err := e.Run(ctx, "prompt")
		cancel()
		want := 1
		if before {
			want = 0
		}
		if !errors.Is(err, context.Canceled) || executed != want || generated != want {
			t.Fatalf("before=%v executed=%d generated=%d err=%v", before, executed, generated, err)
		}
	}
}

func TestToolCallLimitStopsExecution(t *testing.T) {
	executed := 0
	e := NewAgentEngine(providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
		return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "retry", Name: "repeat"}}}, nil
	}), registryStub{execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
		executed++
		return schema.ToolResult{ToolCallID: c.ID}
	}}, "/work")
	if err := e.Run(context.Background(), "repeat"); err == nil || executed != 8 {
		t.Fatalf("executed=%d err=%v", executed, err)
	}
}
