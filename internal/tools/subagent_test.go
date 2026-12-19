package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type recordingRunner struct {
	calls int
	task  string
	child Registry
	err   error
}

func (r *recordingRunner) RunSub(_ context.Context, task string, child Registry, _ SubagentReporter) (string, error) {
	r.calls++
	r.task, r.child = task, child
	return "summary", r.err
}

func TestSubagentTool(t *testing.T) {
	r := new(recordingRunner)
	parent, child := NewRegistry(), NewRegistry()
	tool := NewSubagentTool(r, child, nil)
	parent.Register(tool)
	call := schema.ToolCall{ID: "D", Name: "spawn_subagent"}
	for _, raw := range []string{`{`, `{}`, `null`, `{"task_prompt":null}`, `{"task_prompt":1}`, `{"task_prompt":"  "}`, `{"task_prompt":""}`, `{"task_prompt":"a","task_prompt":"b"}`} {
		call.Arguments = []byte(raw)
		if got := parent.Execute(t.Context(), call); !got.IsError || got.ToolCallID != "D" || r.calls != 0 {
			t.Fatalf("%s: %+v calls=%d", raw, got, r.calls)
		}
	}
	call.Arguments = []byte(`{"task_prompt":"find"}`)
	if got := parent.Execute(t.Context(), call); got.IsError || got.ToolCallID != "D" || got.Output != "summary" || r.calls != 1 || r.child != child || r.task != "find" {
		t.Fatal(got, r)
	}
	r.err = errors.New("private")
	if out, err := tool.Execute(t.Context(), call.Arguments); out != "" || !errors.Is(err, r.err) {
		t.Fatal(out, err)
	}
	if got := parent.Execute(t.Context(), call); !got.IsError || got.ToolCallID != "D" || strings.Contains(got.Output, "private") {
		t.Fatal(got)
	}
	deny := func(context.Context, schema.ToolCall) (bool, string) { return false, "blocked" }
	parent.Use(deny)
	before := r.calls
	if got := parent.Execute(t.Context(), call); got.Output != "blocked" || !got.IsError || got.ToolCallID != "D" || r.calls != before {
		t.Fatal(got)
	}
	reader := &probe{name: "read_file"}
	child.Register(reader)
	child.Use(deny)
	if got := child.Execute(t.Context(), schema.ToolCall{ID: "R", Name: "read_file"}); !got.IsError || got.ToolCallID != "R" || got.Output != "blocked" || reader.calls != 0 {
		t.Fatal(got)
	}
}
