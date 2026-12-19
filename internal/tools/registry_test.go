package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"reflect"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/schema"
)

type stubRegistry struct{ definitions []schema.ToolDefinition }

func (r stubRegistry) GetAvailableTools() []schema.ToolDefinition { return r.definitions }

func (stubRegistry) Execute(_ context.Context, call schema.ToolCall) schema.ToolResult {
	if call.Name == "fail" {
		return schema.ToolResult{ToolCallID: call.ID, Output: "raw error", IsError: true}
	}
	return schema.ToolResult{ToolCallID: call.ID, Output: "raw output"}
}

func TestRegistryContract(t *testing.T) {
	definitions := []schema.ToolDefinition{{Name: "echo", Description: "echo input", InputSchema: map[string]any{"type": "object"}}}
	var registry Registry = stubRegistry{definitions: definitions}
	if got := registry.GetAvailableTools(); !reflect.DeepEqual(got, definitions) {
		t.Fatalf("definitions = %#v", got)
	}
	for _, tt := range []struct {
		call schema.ToolCall
		want schema.ToolResult
	}{
		{schema.ToolCall{ID: "A", Name: "fail"}, schema.ToolResult{ToolCallID: "A", Output: "raw error", IsError: true}},
		{schema.ToolCall{ID: "B", Name: "echo"}, schema.ToolResult{ToolCallID: "B", Output: "raw output"}},
	} {
		if got := registry.Execute(context.Background(), tt.call); got != tt.want {
			t.Fatalf("Execute(%s) = %#v, want %#v", tt.call.ID, got, tt.want)
		}
	}
}

func (stubRegistry) Register(BaseTool) {}

type probe struct {
	name, value string
	calls       int
	ctx         context.Context
	args        string
	err         error
}

func (p *probe) Name() string { return p.name }

func (p *probe) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: "other", Description: p.value}
}

func (p *probe) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	p.calls++
	p.ctx, p.args = ctx, string(args)
	return p.value, p.err
}

func TestRegistryReplacement(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	a, b := NewRegistry(), NewRegistry()
	old := &probe{name: "probe", value: "OLD"}
	fresh := &probe{name: "probe", value: " NEW "}
	other := &probe{name: "other", value: "keep"}
	a.Register(other)
	a.Register(old)
	b.Register(old)
	a.Register(fresh)
	if strings.Count(logs.String(), "\n") != 1 {
		t.Fatal(logs.String())
	}
	defs := a.GetAvailableTools()
	got := map[string]string{}
	for _, d := range defs {
		got[d.Name] = d.Description
	}
	if len(defs) != 2 || got["probe"] != " NEW " || got["other"] != "keep" || b.GetAvailableTools()[0].Description != "OLD" {
		t.Fatal(defs)
	}
	a.Register(&probe{name: "fail", value: "private", err: errors.New("private")})
	ctx := t.Context()
	for _, name := range []string{"fail", "private"} {
		f := a.Execute(ctx, schema.ToolCall{ID: "F", Name: name})
		if !f.IsError || f.ToolCallID != "F" || f.Output == "" || strings.Contains(f.Output+logs.String(), "private") {
			t.Fatal(f)
		}
	}
	raw := "  { } "
	call := schema.ToolCall{ID: "G", Name: "probe", Arguments: json.RawMessage(raw)}
	if g := a.Execute(ctx, call); g != (schema.ToolResult{ToolCallID: "G", Output: " NEW "}) || fresh.ctx != ctx || fresh.args != raw || fresh.calls != 1 || old.calls != 0 {
		t.Fatal(g)
	}
	if b.Execute(ctx, call).Output != "OLD" || a.Execute(ctx, schema.ToolCall{Name: "other"}).Output != "keep" {
		t.Fatal("registry isolation")
	}
}

func TestRegistryPrivateError(t *testing.T) {
	for _, name := range []string{"bash", "read_file", "edit_file"} {
		t.Run(name, func(t *testing.T) {
			r := NewRegistry()
			r.Register(&probe{name: name, value: "PRIVATE", err: errors.New("permission denied: PRIVATE")})
			got := r.Execute(t.Context(), schema.ToolCall{Name: name, ID: "F"})
			if got != (schema.ToolResult{ToolCallID: "F", IsError: true, Output: "tool execution failed"}) {
				t.Fatal(got)
			}
		})
	}
}

func (stubRegistry) Use(MiddlewareFunc) {}

func TestMiddlewareOrder(t *testing.T) {
	for _, tc := range []struct {
		name, tool, order, output string
		calls                     int
	}{
		{"unknown", "missing", "", "unknown tool", 0}, {"bare", "probe", "", "ok", 1},
		{"pass", "probe", "abc", "ok", 1}, {"deny", "probe", "ab", "denied", 0},
		{"empty", "probe", "a", "tool denied", 0}, {"cancel", "probe", "abc", "context canceled", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := NewRegistry()
			p := &probe{name: "probe", value: "ok"}
			r.Register(p)
			order := ""
			if tc.name != "bare" {
				for _, step := range []string{"a", "b", "c"} {
					r.Use(func(_ context.Context, c schema.ToolCall) (bool, string) {
						order += step
						if string(c.Arguments) != "123" {
							t.Fatal("mutated arguments")
						}
						c.Arguments[0] = '4'
						if tc.name == "empty" {
							return false, ""
						}
						if tc.name == "cancel" && step == "c" {
							cancel()
						}
						return !(tc.name == "deny" && step == "b"), "denied"
					})
				}
			}
			call := schema.ToolCall{ID: "id", Name: tc.tool, Arguments: json.RawMessage("123")}
			got := r.Execute(ctx, call)
			if order != tc.order || got.ToolCallID != "id" || got.Output != tc.output || got.IsError != (tc.calls == 0) || p.calls != tc.calls || string(call.Arguments) != "123" || p.calls > 0 && p.args != "123" {
				t.Fatal(order, got, p)
			}
		})
	}
}

func TestTraceToolStatus(t *testing.T) {
	for _, tc := range []struct {
		name, reason, status, output string
		calls                        int
	}{
		{"unknown", "", "error", "unknown tool", 0},
		{"deny", "", "intercepted", "tool denied", 0},
		{"deny", "PRIVATE", "intercepted", "PRIVATE", 0},
		{"failure", "", "error", "tool execution failed", 1},
		{"success", "", "ok", "PRIVATE", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, turn := observability.StartSpan(t.Context(), "Turn-1")
			r := NewRegistry()
			p := &probe{name: "read_file", value: "PRIVATE"}
			if tc.name == "failure" {
				p.err = errors.New("PRIVATE")
			}
			if tc.name != "unknown" {
				r.Register(p)
			} else {
				p.name = "PRIVATE"
			}
			r.Use(func(context.Context, schema.ToolCall) (bool, string) { return tc.name != "deny", tc.reason })
			got := r.Execute(ctx, schema.ToolCall{ID: "PRIVATE-id", Name: p.name, Arguments: json.RawMessage("PRIVATE{")})
			if got.ToolCallID != "PRIVATE-id" || got.IsError != (tc.status != "ok") || got.Output != tc.output || p.calls != tc.calls || len(turn.Children) != 1 {
				t.Fatal(got, p.calls)
			}
			span := turn.Children[0]
			data, err := json.Marshal(span)
			if err != nil || bytes.Contains(data, []byte("PRIVATE")) || span.EndTime.IsZero() || span.Attributes["status"] != tc.status || (span.Attributes["intercepted"] == true) != (tc.name == "deny") || span.Attributes["args_summary"] == nil {
				t.Fatal(string(data), err)
			}
		})
	}
}
