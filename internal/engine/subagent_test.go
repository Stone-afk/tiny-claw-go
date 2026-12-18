package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func subCall(id, name string, args map[string]string) schema.ToolCall {
	raw, _ := json.Marshal(args)
	return schema.ToolCall{ID: id, Name: name, Arguments: raw}
}

func subReply(text string, calls ...schema.ToolCall) *schema.Message {
	return &schema.Message{Role: schema.RoleAssistant, Content: text, ToolCalls: calls}
}

func childReader(t *testing.T, dir string) tools.Registry {
	t.Helper()
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close() })
	child := tools.NewRegistry()
	child.Register(reader)
	return child
}

func TestSubagentDelegation(t *testing.T) {
	dir := t.TempDir()
	for path, data := range map[string]string{"docs/index.txt": "legacy/build.txt", "legacy/build.txt": "release=DEMO-17\nCHILD_ONLY"} {
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	parent, child := tools.NewRegistry(), childReader(t, dir)
	writer, err := tools.NewWriteFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	parent.Register(writer)
	writes := 0
	parent.Use(func(_ context.Context, c schema.ToolCall) (bool, string) {
		if c.Name == "write_file" {
			writes++
		}
		return true, ""
	})
	if got := child.Execute(t.Context(), subCall("bad", "write_file", map[string]string{"path": "report.md", "content": "bad"})); !got.IsError || got.ToolCallID != "bad" {
		t.Fatal(got)
	}
	var requests [][]schema.Message
	var path string
	const summary = "legacy/build.txt release=DEMO-17"
	model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		requests = append(requests, slices.Clone(h))
		n := len(requests)
		names := []string{}
		for _, d := range defs {
			names = append(names, d.Name)
		}
		slices.Sort(names)
		if n >= 2 && n <= 4 {
			if !slices.Equal(names, []string{"read_file"}) || h[0].Role != schema.RoleSystem || h[1].Content != "查发布号" || len(h) != 2*(n-1) {
				t.Fatal(n, names, h)
			}
		} else if !slices.Equal(names, []string{"spawn_subagent", "write_file"}) {
			t.Fatal(n, names)
		}
		last := h[len(h)-1]
		switch n {
		case 1:
			return subReply("", subCall("D", "spawn_subagent", map[string]string{"task_prompt": "查发布号"})), nil
		case 2:
			return subReply("", subCall("index", "read_file", map[string]string{"path": "docs/index.txt"})), nil
		case 3:
			if last.ToolCallID != "index" {
				t.Fatal(last)
			}
			path = last.Content
			return subReply("", subCall("build", "read_file", map[string]string{"path": path})), nil
		case 4:
			if last.ToolCallID != "build" || !strings.Contains(last.Content, "CHILD_ONLY") {
				t.Fatal(last)
			}
			line, _, _ := strings.Cut(last.Content, "\n")
			return subReply(path + " " + line), nil
		case 5:
			if last.ToolCallID != "D" || last.Content != summary || writes != 0 {
				t.Fatal(last, writes)
			}
			return subReply("", subCall("W", "write_file", map[string]string{"path": "report.md", "content": last.Content})), nil
		case 6:
			if last.ToolCallID != "W" || last.Content != "report.md" {
				t.Fatal(last)
			}
			return subReply("done"), nil
		default:
			t.Fatal(n)
			return nil, nil
		}
	})
	e := NewAgentEngine(model, parent, dir, false, false)
	parent.Register(tools.NewSubagentTool(e, child, nil))
	s := &session.Session{WorkDir: dir}
	if err := e.Handle(t.Context(), s, "MAIN_ONLY", nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil || string(data) != summary || writes != 1 || len(requests) != 6 {
		t.Fatal(string(data), err, writes, len(requests))
	}
	for i, h := range append(requests, s.GetWorkingMemory(0)) {
		raw, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		if i >= 1 && i <= 3 {
			if strings.Contains(string(raw), "MAIN_ONLY") {
				t.Fatal(i, h)
			}
		} else if strings.Contains(string(raw), "CHILD_ONLY") || strings.Contains(string(raw), "read_file") || !strings.Contains(string(raw), "MAIN_ONLY") {
			t.Fatal(i, h)
		}
	}
}

func TestSubagentRecoveryAndIsolation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "found"), []byte("first-only"), 0600); err != nil {
		t.Fatal(err)
	}
	step := 0
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		step++
		last := h[len(h)-1]
		switch step {
		case 1:
			return subReply("", missingRead("R")), nil
		case 2:
			if last.ToolCallID != "R" || !strings.Contains(last.Content, "相对路径") {
				t.Fatal(last)
			}
			return subReply("", subCall("R", "read_file", map[string]string{"path": "found"})), nil
		case 3:
			if last.Content != "first-only" {
				t.Fatal(last)
			}
			return subReply("recovered"), nil
		default:
			if len(h) != 2 || last.Content != "again" {
				t.Fatal(h)
			}
			return nil, errors.New("private " + dir)
		}
	})
	parent := tools.NewRegistry()
	e := NewAgentEngine(model, parent, dir, true, true)
	parent.Register(tools.NewSubagentTool(e, childReader(t, dir), nil))
	for i, task := range []string{"find", "again"} {
		got := parent.Execute(t.Context(), subCall("D", "spawn_subagent", map[string]string{"task_prompt": task}))
		if got.ToolCallID != "D" || got.IsError != (i == 1) || got.Output != []string{"recovered", "tool execution failed"}[i] {
			t.Fatal(got)
		}
	}
	if step != 4 {
		t.Fatal(step)
	}
}
