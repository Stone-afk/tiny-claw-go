package engine

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func missingRead(id string) schema.ToolCall {
	return schema.ToolCall{ID: id, Name: "read_file", Arguments: []byte(`{"path":"missing.txt"}`)}
}

func checkReminder(t *testing.T, m schema.Message, name string) {
	t.Helper()
	want := "[SYSTEM REMINDER 警告] " + name + " 相同参数已失败 3 次，请换方案或报告缺少的输入。"
	if m.Role != schema.RoleUser || m.ToolCallID != "" || len(m.ToolCalls) != 0 || m.Content != want {
		t.Fatalf("unexpected reminder: %+v", m)
	}
}

func TestReminder(t *testing.T) {
	dir := t.TempDir()
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	reg := tools.NewRegistry()
	reg.Register(reader)
	n := 0
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		want := 2 + 2*n
		if n == 3 {
			want++
		}
		if len(h) != want {
			t.Fatal(h)
		}
		for i := 1; i <= n; i++ {
			result := h[2*i+1]
			if result.Role != schema.RoleUser || result.ToolCallID != fmt.Sprint(i) || !strings.Contains(result.Content, "no such file or directory"+guide) || !strings.Contains(result.Content, "相对路径") {
				t.Fatal(result)
			}
		}
		if n == 3 {
			checkReminder(t, h[len(h)-1], "read_file")
			return &schema.Message{Role: schema.RoleAssistant, Content: "缺少 missing.txt"}, nil
		}
		n++
		return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{missingRead(fmt.Sprint(n))}}, nil
	})
	s := fresh(dir)
	if err := NewAgentEngine(model, reg, dir, false, false).Handle(t.Context(), s, "读取 missing.txt", nil); err != nil {
		t.Fatal(err)
	}
	if n != 3 || s.GetWorkingMemory(1)[0].Content != "缺少 missing.txt" {
		t.Fatal(s.GetWorkingMemory(0))
	}

	// Even equivalent JSON with different whitespace or key order is a separate operation.
	a := schema.ToolCall{Name: "A", Arguments: []byte(`{"x":1,"y":2}`)}
	for _, tc := range []struct {
		name  string
		other schema.ToolCall
	}{
		{"tool", schema.ToolCall{Name: "B", Arguments: a.Arguments}},
		{"value", schema.ToolCall{Name: "A", Arguments: []byte(`{"x":2,"y":2}`)}},
		{"space", schema.ToolCall{Name: "A", Arguments: []byte(`{"x":1, "y":2}`)}},
		{"order", schema.ToolCall{Name: "A", Arguments: []byte(`{"y":2,"x":1}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r ReminderInjector
			b := tc.other
			for i, c := range []schema.ToolCall{a, b, a, a, a, b, {Name: "success"}, b, a, a, a} {
				c.ID = fmt.Sprint(i)
				m := r.CheckAndInject(c, schema.ToolResult{IsError: i != 6, Output: fmt.Sprint(i)})
				if i == 3 || i == 10 {
					if m == nil {
						t.Fatalf("missing reminder at %d", i)
					}
					checkReminder(t, *m, "A")
				} else if m != nil {
					t.Fatalf("unexpected reminder at %d", i)
				}
			}
		})
	}
}

type reverseReporter struct {
	traceReporter
	secondDone chan struct{}
}

func (r *reverseReporter) OnToolResult(_ context.Context, _, output string, _ bool) {
	if output == "second" {
		close(r.secondDone)
	}
}

func TestReminderAcrossBatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		success string
		want    []string
	}{
		{"second fails first", "", []string{"read_file"}},
		{"success before", "first", nil},
		{"success after", "second", []string{"read_file"}},
		{"two reminders", "", []string{"other", "read_file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			r := &reverseReporter{secondDone: make(chan struct{})}
			reg := registryStub{execute: func(ctx context.Context, c schema.ToolCall) schema.ToolResult {
				if c.ID == "first" && c.Name == "read_file" {
					select {
					case <-r.secondDone:
					case <-ctx.Done():
					}
				}
				return schema.ToolResult{ToolCallID: c.ID, Output: c.ID, IsError: c.ID != tc.success}
			}}
			a, b := missingRead("first"), missingRead("second")
			b.Arguments = []byte(`{"path":"other"}`)
			if tc.success != "second" {
				a.Arguments, b.Arguments = b.Arguments, a.Arguments
			}
			batches := [][]schema.ToolCall{{missingRead("1")}, {missingRead("2")}}
			if len(tc.want) == 2 {
				a.Name = "other"
				for i := range batches {
					extra := a
					extra.ID = fmt.Sprintf("other%d", i)
					batches[i] = append(batches[i], extra)
				}
			}
			batches = append(batches, []schema.ToolCall{a, b})
			if tc.success == "second" {
				batches = append(batches, []schema.ToolCall{missingRead("4"), missingRead("5")})
			}
			dir := t.TempDir()
			s := fresh(dir)
			round := 0
			model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
				if !reflect.DeepEqual(h[1:], s.GetWorkingMemory(0)) {
					t.Fatal(h)
				}
				if round > 0 {
					batch := batches[round-1]
					n := 0
					if round == 3 {
						n = len(tc.want)
					}
					tail := h[len(h)-len(batch)-n-1:]
					if !reflect.DeepEqual(tail[0].ToolCalls, batch) {
						t.Fatal(tail)
					}
					for i, c := range batch {
						m := tail[i+1]
						if m.Role != schema.RoleUser || m.ToolCallID != c.ID || m.Content != c.ID {
							t.Fatal(tail)
						}
					}
					for i := 0; i < n; i++ {
						checkReminder(t, tail[1+len(batch)+i], tc.want[i])
					}
				}
				if round == len(batches) {
					return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
				}
				round++
				return &schema.Message{Role: schema.RoleAssistant, ToolCalls: batches[round-1]}, nil
			})
			if err := NewAgentEngine(model, reg, dir, false, false).Handle(ctx, s, "batch", r); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReminderRunIsolation(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	paused, resume := make(chan struct{}), make(chan struct{})
	reg := registryStub{execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
		return schema.ToolResult{IsError: c.ID != "success", Output: c.ID}
	}}
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		// Inspect only this task, even when the session retains an earlier reminder.
		start := len(h) - 1
		for start > 0 && (h[start].Role != schema.RoleUser || h[start].ToolCallID != "" || strings.HasPrefix(h[start].Content, "[SYSTEM")) {
			start--
		}
		task := h[start].Content
		current := h[start+1:]
		if task == "B" {
			if len(current) == 0 {
				return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{missingRead("success")}}, nil
			}
			current = current[2:]
		}
		if task == "A" && len(current) == 4 {
			close(paused)
			select {
			case <-resume:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(current) == 7 {
			return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
		}
		if len(current)%2 != 0 || len(current) >= 6 {
			return nil, fmt.Errorf("wrong reminder timing: %v", current)
		}
		return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{missingRead(fmt.Sprint(len(current)))}}, nil
	})
	e := NewAgentEngine(model, reg, dir, false, false)
	a, b := fresh(dir), fresh(dir)
	done := make(chan error, 1)
	go func() { done <- e.Handle(ctx, a, "A", nil) }()
	select {
	case <-paused:
	case err := <-done:
		t.Fatalf("A exited early: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	errB := e.Handle(ctx, b, "B", nil)
	close(resume)
	if errA := <-done; errA != nil || errB != nil {
		t.Fatalf("A=%v B=%v", errA, errB)
	}
	checkReminder(t, a.GetWorkingMemory(2)[0], "read_file")
	checkReminder(t, b.GetWorkingMemory(2)[0], "read_file")
	if err := e.Handle(ctx, a, "again", nil); err != nil {
		t.Fatal(err)
	}
	checkReminder(t, a.GetWorkingMemory(2)[0], "read_file")
}
