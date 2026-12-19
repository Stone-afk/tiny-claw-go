package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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

// These scripts issue one call per turn. Observe both sides of the real
// registry so a model response alone cannot stand in for a tool result.
type delegationRegistry struct {
	tools.Registry
	calls   []schema.ToolCall
	results []schema.ToolResult
}

func (r *delegationRegistry) Execute(ctx context.Context, c schema.ToolCall) schema.ToolResult {
	snapshot := c
	snapshot.Arguments = slices.Clone(c.Arguments)
	r.calls = append(r.calls, snapshot)
	result := r.Registry.Execute(ctx, c)
	r.results = append(r.results, result)
	return result
}

func (r *delegationRegistry) check(t *testing.T, n int, call schema.ToolCall, output string, failed bool) {
	t.Helper()
	want := schema.ToolResult{ToolCallID: call.ID, Output: output, IsError: failed}
	if len(r.calls) != n || len(r.results) != n || !reflect.DeepEqual(r.calls[n-1], call) || r.results[n-1] != want {
		t.Fatalf("want #%d %+v -> %+v, got %+v / %+v", n, call, want, r.calls, r.results)
	}
}

func TestSubagentDelegation(t *testing.T) {
	t.Run("report", func(t *testing.T) { testDelegation(t, false) })
	t.Run("exhausted", func(t *testing.T) { testDelegation(t, true) })
}

func testDelegation(t *testing.T, exhausted bool) {
	const (
		index    = "docs/index.txt"
		build    = "legacy/build.txt"
		evidence = "release=DEMO-17\nCHILD_ONLY"
		summary  = "legacy/build.txt release=DEMO-17"
		task     = "查发布号"
	)
	dir := t.TempDir()
	for path, data := range map[string]string{index: build, build: evidence} {
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	parent := &delegationRegistry{Registry: tools.NewRegistry()}
	child := &delegationRegistry{Registry: childReader(t, dir)}
	writer, err := tools.NewWriteFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	parent.Register(writer)
	if got := child.Registry.Execute(t.Context(), subCall("bad", "write_file", map[string]string{"path": "report.md", "content": "bad"})); !got.IsError || got.ToolCallID != "bad" {
		t.Fatal(got)
	}
	report := filepath.Join(dir, "report.md")
	noReport := func() {
		t.Helper()
		if _, err := os.Stat(report); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected no report, stat: %v", err)
		}
	}
	s := &session.Session{WorkDir: dir}
	reporter := &traceReporter{}
	delegate := subCall("D", "spawn_subagent", map[string]string{"task_prompt": task})
	mainHistory := []schema.Message{{Role: schema.RoleUser, Content: "MAIN_ONLY"}}
	childHistory := []schema.Message{{Role: schema.RoleUser, Content: task}}
	// Keep immutable snapshots even if later turns reuse message slices.
	var requests []string
	checkHistory := func(h, want []schema.Message, forbidden string) {
		t.Helper()
		raw, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		requests = append(requests, string(raw))
		if strings.Contains(string(raw), forbidden) || len(h) == 0 || h[0].Role != schema.RoleSystem ||
			strings.TrimSpace(h[0].Content) == "" || len(h[0].ToolCalls) != 0 || h[0].ToolCallID != "" || !reflect.DeepEqual(h[1:], want) {
			t.Fatalf("history = %+v, want system followed by %+v", h, want)
		}
	}
	pair := func(c schema.ToolCall, output string) []schema.Message {
		return []schema.Message{*subReply("", c), {Role: schema.RoleUser, ToolCallID: c.ID, Content: output}}
	}
	var mainTurns, childTurns int
	path := index
	var read, write schema.ToolCall
	model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		names := []string{}
		for _, d := range defs {
			names = append(names, d.Name)
		}
		slices.Sort(names)
		if slices.Equal(names, []string{"read_file"}) {
			childTurns++
			if childTurns > 10 || mainTurns != 1 || !reflect.DeepEqual(parent.calls, []schema.ToolCall{delegate}) || len(parent.results) != 0 || !reflect.DeepEqual(s.GetWorkingMemory(0), mainHistory) {
				t.Fatalf("unexpected child turn %d during main turn %d: %+v", childTurns, mainTurns, parent)
			}
			if childTurns > 1 {
				output := build
				if childTurns > 2 {
					output = evidence
				}
				child.check(t, childTurns-1, read, output, false)
				childHistory = append(childHistory, pair(read, output)...)
			}
			checkHistory(h, childHistory, "MAIN_ONLY")

			if childTurns == 2 {
				path = h[len(h)-1].Content
			}

			if childTurns == 3 && !exhausted {
				line, _, _ := strings.Cut(h[len(h)-1].Content, "\n")
				return subReply(path + " " + line), nil
			}
			read = subCall(fmt.Sprintf("R%d", childTurns), "read_file", map[string]string{"path": path})
			return subReply("", read), nil
		}
		if !slices.Equal(names, []string{"spawn_subagent", "write_file"}) {
			t.Fatal(names)
		}
		mainTurns++
		switch mainTurns {
		case 1:
			checkHistory(h, mainHistory, "CHILD_ONLY")
			return subReply("", delegate), nil
		case 2:
			noReport()
			output, turns := summary, 3
			if exhausted {
				output, turns = "tool execution failed", 10
				child.check(t, 10, read, evidence, false)
			}
			if childTurns != turns {
				t.Fatalf("child turns = %d, want %d", childTurns, turns)
			}
			parent.check(t, 1, delegate, output, exhausted)
			mainHistory = append(mainHistory, pair(delegate, output)...)
			checkHistory(h, mainHistory, "CHILD_ONLY")
			if exhausted {
				return subReply("委派失败"), nil
			}
			write = subCall("W", "write_file", map[string]string{"path": "report.md", "content": h[len(h)-1].Content})
			return subReply("", write), nil
		case 3:
			parent.check(t, 2, write, "report.md", false)
			mainHistory = append(mainHistory, pair(write, "report.md")...)
			checkHistory(h, mainHistory, "CHILD_ONLY")
			data, err := os.ReadFile(report)
			if err != nil || string(data) != summary {
				t.Fatal(string(data), err)
			}
			return subReply("已写入 " + h[len(h)-1].Content + "：" + h[len(h)-3].Content), nil
		default:
			t.Fatalf("unexpected main turn %d", mainTurns)
			return nil, nil
		}
	})
	e := NewAgentEngine(model, parent, dir, false, false)
	parent.Register(tools.NewSubagentTool(e, child, nil))
	if err := e.Handle(t.Context(), s, "MAIN_ONLY", reporter); err != nil {
		t.Fatal(err)
	}
	wantRequests := 6
	if exhausted {
		wantRequests = 12
	}
	if len(requests) != wantRequests {
		t.Fatalf("want %d requests, got %d: %v", wantRequests, len(requests), requests)
	}
	answer := "已写入 report.md：" + summary
	events := []string{"spawn_subagent" + string(delegate.Arguments)}
	if exhausted {
		noReport()
		answer = "委派失败"
		events = append(events, "spawn_subagent:true:tool execution failed")
	} else {
		events = append(events, "spawn_subagent:false:"+summary, "write_file"+string(write.Arguments), "write_file:false:report.md")
	}
	if !slices.Equal(reporter.events, append(events, answer)) {
		t.Fatalf("reporter: %q", reporter.events)
	}
	if got := s.GetWorkingMemory(0); !reflect.DeepEqual(got, append(mainHistory, *subReply(answer))) {
		t.Fatalf("final session: %+v", got)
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
