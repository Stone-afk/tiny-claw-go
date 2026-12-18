package engine

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type traceReporter struct {
	mu     sync.Mutex
	events []string
}

func (r *traceReporter) add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, s)
}
func (r *traceReporter) OnThinking(context.Context)                      { r.add("thinking") }
func (r *traceReporter) OnMessage(_ context.Context, text string)        { r.add(text) }
func (r *traceReporter) OnToolCall(_ context.Context, name, args string) { r.add(name + args) }
func (r *traceReporter) OnToolResult(_ context.Context, name, text string, failed bool) {
	r.add(fmt.Sprintf("%s:%t:%s", name, failed, text))
}

func TestReporterParallelPreviews(t *testing.T) {
	output := func(id string) string { return strings.Repeat(id, 199) + "中suffix" }
	registry := registryStub{
		definitions: func() []schema.ToolDefinition { return []schema.ToolDefinition{{Name: "read_file"}} },
		execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
			return schema.ToolResult{Output: output(c.ID), IsError: c.ID == "B"}
		},
	}
	round := 0
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		round++
		m := &schema.Message{Role: schema.RoleAssistant}
		switch round {
		case 1, 3:
			m.Content = "private plan"
		case 2:
			m.Content = "working"
			for _, id := range []string{"A", "B"} {
				m.ToolCalls = append(m.ToolCalls, schema.ToolCall{ID: id, Name: "read_file", Arguments: []byte(fmt.Sprintf(`{"path":%q}`, id))})
			}
		case 4:
			for i, id := range []string{"A", "B"} {
				if h[3+i].ToolCallID != id || h[3+i].Content != output(id) {
					t.Fatalf("lost observation: %#v", h)
				}
			}
			// An empty final Action must not emit a message.
		}
		return m, nil
	})
	r := &traceReporter{}
	if err := NewAgentEngine(model, registry, "", true, false).Handle(t.Context(), fresh(""), "prompt", r); err != nil {
		t.Fatal(err)
	}
	got := r.events
	if len(got) != 7 || !reflect.DeepEqual(got[:2], []string{"thinking", "working"}) || got[6] != "thinking" {
		t.Fatalf("events: %q", got)
	}
	for _, id := range []string{"A", "B"} {
		call := slices.Index(got, fmt.Sprintf(`read_file{"path":%q}`, id))
		result := slices.Index(got, fmt.Sprintf("read_file:%t:%s…", id == "B", strings.Repeat(id, 197)))
		if call < 2 || result <= call {
			t.Fatalf("bad order or preview %s: %q", id, got)
		}
	}
}

func TestPreview(t *testing.T) {
	for _, s := range []string{"", strings.Repeat("a", 200), strings.Repeat("中", 70), "a\xffb", strings.Repeat("a", 196) + "中xx"} {
		got := preview(s)
		if len(got) > 200 || !utf8.ValidString(got) || len(s) <= 200 && utf8.ValidString(s) && got != s {
			t.Fatalf("preview %q", got)
		}
	}
}
