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

const (
	indexFile      = "docs/index.txt"
	buildFile      = "legacy/build.txt"
	buildContents  = "release=DEMO-17\nCHILD_ONLY"
	releaseSummary = "legacy/build.txt release=DEMO-17"
	delegatedTask  = "查发布号"
)

func TestSubagentDelegation(t *testing.T) {
	t.Run("report", testDelegationReport)
	t.Run("exhausted", testDelegationExhausted)
}

func testDelegationReport(t *testing.T) {
	f := newDelegationFixture(t)
	var indexRead, buildRead, write schema.ToolCall
	var path, summary string

	f.run(t, 6, func(turn int, lastContent string) *schema.Message {
		switch turn {
		// 主助手委派调查。
		case 1:
			return subReply("", f.delegate)
		// 子助手先读索引，再按索引回执读取证据。
		case 2:
			indexRead = readCall(1, indexFile)
			return subReply("", indexRead)
		case 3:
			f.child.requireSuccess(t, indexRead, buildFile)
			path = lastContent
			buildRead = readCall(2, path)
			return subReply("", buildRead)
		case 4:
			f.child.requireSuccess(t, buildRead, buildContents)
			release, _, _ := strings.Cut(lastContent, "\n")
			return subReply(path + " " + release)
		// 主助手收到摘要才写报告，确认落盘后再回答用户。
		case 5:
			f.requireNoReport(t)
			f.parent.requireSuccess(t, f.delegate, releaseSummary)
			summary = lastContent
			write = subCall("W", "write_file", map[string]string{"path": "report.md", "content": summary})
			return subReply("", write)
		case 6:
			f.parent.requireSuccess(t, write, "report.md")
			data, err := os.ReadFile(f.report)
			if err != nil || string(data) != releaseSummary {
				t.Fatalf("report.md = %q, err = %v", data, err)
			}
			return subReply("已写入 " + lastContent + "：" + summary)
		}
		t.Fatalf("unexpected turn %d", turn)
		return nil
	})
	f.requireAnswer(t, "已写入 report.md："+releaseSummary,
		"spawn_subagent:false:"+releaseSummary,
		"write_file"+string(write.Arguments),
		"write_file:false:report.md",
	)
}

func testDelegationExhausted(t *testing.T) {
	f := newDelegationFixture(t)
	var read schema.ToolCall
	path := indexFile
	const lastRead = 1 + 10 // 主助手委派一次，子助手连续读十次。
	f.run(t, lastRead+1, func(turn int, lastContent string) *schema.Message {
		switch turn {
		case 1:
			return subReply("", f.delegate)
		case 2:
			read = readCall(1, indexFile)
		case 3:
			f.child.requireSuccess(t, read, buildFile)
			path = lastContent
			read = readCall(2, path)
		case lastRead + 1:
			// 第十次读取完成后必须回到主助手，不能再发起子推理。
			f.child.requireSuccess(t, read, buildContents)
			f.parent.requireResult(t, f.delegate, schema.ToolResult{
				ToolCallID: f.delegate.ID, IsError: true, Output: "tool execution failed",
			})
			f.requireNoReport(t)
			return subReply("委派失败")
		default:
			f.child.requireSuccess(t, read, buildContents)
			read = readCall(turn-1, path)
		}
		return subReply("", read)
	})
	f.requireNoReport(t)
	f.requireAnswer(t, "委派失败", "spawn_subagent:true:tool execution failed")
}

func readCall(round int, path string) schema.ToolCall {
	return subCall(fmt.Sprintf("R%d", round), "read_file", map[string]string{"path": path})
}

type delegationFixture struct {
	parent, child *delegationRegistry
	session       *session.Session
	reporter      *traceReporter
	delegate      schema.ToolCall
	report        string
}

func newDelegationFixture(t *testing.T) *delegationFixture {
	t.Helper()
	dir := t.TempDir()
	for path, data := range map[string]string{indexFile: buildFile, buildFile: buildContents} {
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
	t.Cleanup(func() { writer.Close() })
	parent.Register(writer)
	denied := subCall("bad", "write_file", map[string]string{"path": "report.md", "content": "bad"})
	if got := child.Execute(t.Context(), denied); !got.IsError || got.ToolCallID != denied.ID {
		t.Fatal(got)
	}

	return &delegationFixture{
		parent:   &delegationRegistry{Registry: parent, input: "MAIN_ONLY"},
		child:    &delegationRegistry{Registry: child, input: delegatedTask},
		session:  &session.Session{WorkDir: dir},
		reporter: &traceReporter{},
		delegate: subCall("D", "spawn_subagent", map[string]string{"task_prompt": delegatedTask}),
		report:   filepath.Join(dir, "report.md"),
	}
}

func (f *delegationFixture) requireNoReport(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(f.report); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no report, stat: %v", err)
	}
}

func (f *delegationFixture) requireAnswer(t *testing.T, answer string, events ...string) {
	t.Helper()
	want := append([]string{"spawn_subagent" + string(f.delegate.Arguments)}, events...)
	if !slices.Equal(f.reporter.events, append(want, answer)) {
		t.Fatalf("reporter: %q", f.reporter.events)
	}
	history := append(f.parent.history, *subReply(answer))
	if got := f.session.GetWorkingMemory(0); !reflect.DeepEqual(got, history) {
		t.Fatalf("final session: %+v", got)
	}
}

// 每次 Generate 对应一个步骤。先核对模型实际收到的请求，再让脚本作答。
func (f *delegationFixture) run(t *testing.T, turns int, reply func(turn int, lastContent string) *schema.Message) {
	t.Helper()
	for _, r := range []*delegationRegistry{f.parent, f.child} {
		r.history = []schema.Message{{Role: schema.RoleUser, Content: r.input}}
	}
	var requests []string
	model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		raw, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		requests = append(requests, string(raw))
		turn := len(requests)
		if turn > turns {
			t.Fatalf("unexpected request #%d", turn)
		}

		var names []string
		for _, d := range defs {
			names = append(names, d.Name)
		}
		slices.Sort(names)
		if got := f.session.GetWorkingMemory(0); !reflect.DeepEqual(got, f.parent.history) {
			t.Fatalf("main session at request #%d: %+v", turn, got)
		}
		switch {
		case slices.Equal(names, []string{"read_file"}):
			if !reflect.DeepEqual(f.parent.lastCall, f.delegate) || f.parent.result.ToolCallID != "" {
				t.Fatalf("child request #%d outside delegation", turn)
			}
			f.child.checkRequest(t, h, string(raw), "MAIN_ONLY")
		case slices.Equal(names, []string{"spawn_subagent", "write_file"}):
			f.parent.checkRequest(t, h, string(raw), "CHILD_ONLY")
		default:
			t.Fatalf("request #%d: unexpected tools %v", turn, names)
		}
		return reply(turn, h[len(h)-1].Content), nil
	})
	engine := NewAgentEngine(model, f.parent, f.session.WorkDir, false, false)
	f.parent.Register(tools.NewSubagentTool(engine, f.child, nil))
	if err := engine.Handle(t.Context(), f.session, f.parent.input, f.reporter); err != nil {
		t.Fatal(err)
	}
	if len(requests) != turns {
		t.Fatalf("want %d requests, got %d", turns, len(requests))
	}
}

// 每轮只调用一个工具。用真实注册表的结果还原下一轮应收到的历史。
type delegationRegistry struct {
	tools.Registry
	input      string
	history    []schema.Message
	lastCall   schema.ToolCall
	result     schema.ToolResult
	executions int
	checked    int
}

func (r *delegationRegistry) Execute(ctx context.Context, c schema.ToolCall) schema.ToolResult {
	r.executions++
	r.lastCall = c
	r.lastCall.Arguments = slices.Clone(c.Arguments)
	result := r.Registry.Execute(ctx, c)
	r.result = result
	r.history = append(r.history, *subReply("", r.lastCall), schema.Message{
		Role: schema.RoleUser, ToolCallID: result.ToolCallID, Content: result.Output,
	})
	return result
}

func (r *delegationRegistry) checkRequest(t *testing.T, h []schema.Message, raw, forbidden string) {
	t.Helper()
	if len(h) == 0 || h[0].Role != schema.RoleSystem || strings.TrimSpace(h[0].Content) == "" {
		t.Fatal("missing system prompt")
	}
	if len(h[0].ToolCalls) != 0 || h[0].ToolCallID != "" || strings.Contains(raw, forbidden) {
		t.Fatalf("unexpected tool or leaked marker in %s", raw)
	}
	if !reflect.DeepEqual(h[1:], r.history) {
		t.Fatalf("request history = %+v, want %+v", h[1:], r.history)
	}
}

func (r *delegationRegistry) requireSuccess(t *testing.T, call schema.ToolCall, output string) {
	t.Helper()
	r.requireResult(t, call, schema.ToolResult{ToolCallID: call.ID, Output: output})
}

func (r *delegationRegistry) requireResult(t *testing.T, call schema.ToolCall, want schema.ToolResult) {
	t.Helper()
	if r.executions != r.checked+1 {
		t.Fatalf("%s: expected exactly one new call, got %d", call.ID, r.executions-r.checked)
	}
	if !reflect.DeepEqual(r.lastCall, call) {
		t.Fatalf("call = %+v, want %+v", r.lastCall, call)
	}
	if r.result != want {
		t.Fatalf("receipt = %+v, want %+v", r.result, want)
	}
	r.checked++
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
