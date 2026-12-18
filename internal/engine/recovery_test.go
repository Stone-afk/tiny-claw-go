package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const guide = "\n\n[系统救援指南]: "

func TestRecoveryInRun(t *testing.T) {
	dir := t.TempDir()
	saveRecord(t, dir, "demo.txt", "red")
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	editor, err := tools.NewEditFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Close()
	reg := tools.NewRegistry()
	reg.Register(reader)
	reg.Register(editor)
	var calls []schema.ToolCall
	var results []schema.ToolResult
	recording := registryStub{definitions: reg.GetAvailableTools, execute: func(ctx context.Context, c schema.ToolCall) schema.ToolResult {
		c.Arguments = bytes.Clone(c.Arguments)
		calls = append(calls, c)
		result := reg.Execute(ctx, c)
		results = append(results, result)
		return result
	}}
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		last := h[len(h)-1]
		n := len(calls)
		if n > 0 && (last.Role != schema.RoleUser || last.ToolCallID != calls[n-1].ID || results[n-1].ToolCallID != last.ToolCallID) {
			t.Fatal(last)
		}
		var call schema.ToolCall
		switch n {
		case 0:
			call = schema.ToolCall{ID: "edit-1", Name: "edit_file", Arguments: []byte(`{"path":"demo.txt","old_text":"# stale\nred","new_text":"blue"}`)}
		case 1:
			assertRecord(t, dir, "demo.txt", "red")
			raw := results[0]
			data, _ := json.Marshal(raw)
			t.Logf("%s %s %s", calls[0].Name, calls[0].Arguments, data)
			if !raw.IsError || raw.Output != "请重新读取文件" || !strings.HasPrefix(last.Content, raw.Output+guide) || !strings.Contains(last.Content, "read_file") {
				t.Fatal(last)
			}
			call = schema.ToolCall{ID: "read", Name: "read_file", Arguments: []byte(`{"path":"demo.txt"}`)}
		case 2:
			if results[1].IsError || last.Content != "red" {
				t.Fatal(last)
			}
			args, _ := json.Marshal(map[string]string{"path": "demo.txt", "old_text": last.Content, "new_text": "blue"})
			call = schema.ToolCall{ID: "edit-2", Name: "edit_file", Arguments: args}
		case 3:
			if results[2].IsError || last.Content != results[2].Output {
				t.Fatal(last)
			}
			return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
		default:
			t.Fatal(calls)
		}
		return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{call}}, nil
	})
	if err := NewAgentEngine(model, recording, dir, false, false).Handle(t.Context(), fresh(dir), "edit", nil); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 {
		t.Fatal(calls)
	}
	assertRecord(t, dir, "demo.txt", "blue")
}

// Return the next provider request after a single batch.
func recoveryBatch(t *testing.T, dir string, reg tools.Registry, reporter Reporter, reminderTool string, batch ...schema.ToolCall) []schema.Message {
	t.Helper()
	rounds := 0
	var observations []schema.Message
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		rounds++
		if rounds == 1 {
			return &schema.Message{Role: schema.RoleAssistant, ToolCalls: batch}, nil
		}
		if reminderTool != "" {
			checkReminder(t, h[len(h)-1], reminderTool)
			h = h[:len(h)-1]
		}
		if len(h) != 3+len(batch) {
			t.Fatal(h)
		}
		observations = h[3:]
		for i, m := range observations {
			if m.ToolCallID != batch[i].ID || m.Role != schema.RoleUser {
				t.Fatal(m)
			}
		}
		return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := NewAgentEngine(model, reg, dir, false, false).Handle(ctx, fresh(dir), "check", reporter); err != nil {
		t.Fatal(err)
	}
	if rounds != 2 {
		t.Fatal(rounds)
	}
	return observations
}

type orderedReporter struct {
	traceReporter
	success chan struct{}
}

func (r *orderedReporter) OnToolResult(ctx context.Context, name, text string, failed bool) {
	r.traceReporter.OnToolResult(ctx, name, text, failed)
	if !failed {
		close(r.success)
	}
}

func TestRecoveryReverseReads(t *testing.T) {
	r := &orderedReporter{success: make(chan struct{})}
	started := make(chan struct{})
	const success = "permission denied"
	raw := strings.Repeat("x", 250) + "no such file or directory"
	reg := registryStub{
		definitions: func() []schema.ToolDefinition { return []schema.ToolDefinition{{Name: "read_file"}} },
		execute: func(ctx context.Context, c schema.ToolCall) schema.ToolResult {
			if c.ID == "B" {
				select {
				case <-started:
				case <-ctx.Done():
				}
				return schema.ToolResult{ToolCallID: c.ID, Output: success}
			}
			close(started)
			select {
			case <-r.success:
			case <-ctx.Done():
			}
			return schema.ToolResult{ToolCallID: c.ID, Output: raw, IsError: true}
		}}
	obs := recoveryBatch(t, t.TempDir(), reg, r, "",
		schema.ToolCall{ID: "A", Name: "read_file", Arguments: []byte("{}")},
		schema.ToolCall{ID: "B", Name: "read_file", Arguments: []byte("{}")})
	if !strings.HasPrefix(obs[0].Content, raw+guide) || !strings.Contains(obs[0].Content, "相对路径") || obs[1].Content != success {
		t.Fatal(obs)
	}
	if !slices.Equal(r.events[2:], []string{"read_file:false:" + success, "read_file:true:" + preview(raw), "done"}) {
		t.Fatal(r.events)
	}
}

func TestRecoveryDispatch(t *testing.T) {
	dir := t.TempDir()
	saveRecord(t, dir, "private", "PRIVATE")
	if err := os.Chmod(dir+"/private", 0); err != nil {
		t.Fatal(err)
	}
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	reg := &recordingRegistry{Registry: tools.NewRegistry()}
	reg.Register(reader)
	steps := []struct {
		out string
		err error
	}{
		{"PRIVATE command not found", &tools.BashError{Kind: "exit"}},
		{"syntax error PRIVATE", &tools.BashError{Kind: "exit"}},
		{"PRIVATE", context.DeadlineExceeded},
		{"", &tools.BashError{Kind: "exit"}},
		{"syntax error", nil},
	}
	runs := 0
	bash, err := tools.NewBashToolWithRunner(dir, func(_ context.Context, _, _ string, w io.Writer) error {
		step := steps[runs]
		runs++
		io.WriteString(w, step.out)
		return step.err
	})
	if err != nil {
		t.Fatal(err)
	}
	reg.Register(bash)
	batch := []schema.ToolCall{
		{ID: "missing", Name: "read_file", Arguments: []byte(`{"path":"missing"}`)},
		{ID: "unknown", Name: "other", Arguments: []byte("{}")},
	}
	actions := []string{"相对路径", "", "可用命令", "引号", "缩小", "", ""}
	for _, id := range []string{"command", "syntax", "timeout", "exit", "success"} {
		batch = append(batch, schema.ToolCall{ID: id, Name: "bash", Arguments: []byte(`{"command":"pwd"}`)})
	}
	if f, err := os.Open(dir + "/private"); err == nil {
		f.Close()
		t.Log("privileged user bypasses file permissions")
	} else {
		batch = append(batch, schema.ToolCall{ID: "permission", Name: "read_file", Arguments: []byte(`{"path":"private"}`)})
		actions = append(actions, "停止")
	}
	obs := recoveryBatch(t, dir, reg, nil, "bash", batch...)
	if len(reg.results) != len(batch) || runs != len(steps) {
		t.Fatal(reg.results, runs)
	}
	for i, m := range obs {
		raw := reg.results[i]
		if raw.ToolCallID != m.ToolCallID || raw.IsError != (m.ToolCallID != "success") || strings.Contains(m.Content, "PRIVATE") {
			t.Fatal(m, raw)
		}
		if actions[i] == "" {
			if m.Content != raw.Output {
				t.Fatal(m)
			}
			continue
		}
		if !strings.HasPrefix(m.Content, raw.Output+guide) || strings.Count(m.Content, guide) != 1 || !strings.Contains(m.Content, actions[i]) {
			t.Fatal(m)
		}
	}
}
