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
	"github.com/stone/tiny-claw-go/internal/tools"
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
	e := NewAgentEngine(model, registry, "/work", false, false)
	var output bytes.Buffer
	if err := e.Handle(context.Background(), fresh(e.DefaultDir()), "prompt", &messageRecorder{&output}); err != nil {
		t.Fatal(err)
	}
	stderrWriter.Close()
	logs, err := io.ReadAll(stderrReader)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(logs, []byte("/work")) {
		t.Fatal("workspace path in log")
	}
	for _, want := range []string{`work_dir="[redacted]"`, "round=1", "round=2", `tool_seq=1 is_error=true`, `tool_seq=2 is_error=false`, "task complete"} {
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
	}}, "/work", false, false)
	var output bytes.Buffer
	for i := 0; i < 2; i++ {
		if err := e.Handle(context.Background(), fresh(e.DefaultDir()), "", &messageRecorder{&output}); err != nil {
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
			}}, "/work", false, false)
			err := e.Handle(context.Background(), fresh(e.DefaultDir()), "prompt", nil)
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
		}}, "/work", false, false)
		err := e.Handle(ctx, fresh(e.DefaultDir()), "prompt", nil)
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
	}}, "/work", false, false)
	if err := e.Handle(context.Background(), fresh(e.DefaultDir()), "repeat", nil); err == nil || executed != 8 {
		t.Fatalf("executed=%d err=%v", executed, err)
	}
}

func TestOptionalPlanning(t *testing.T) {
	for _, tt := range []struct {
		name    string
		enabled bool
		plan    string
	}{
		{"disabled", false, "plan"},
		{"enabled", true, "plan"},
		{"empty", true, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			action := schema.Message{Role: schema.RoleAssistant, Content: "working", ToolCalls: []schema.ToolCall{{ID: "A", Name: "echo", Arguments: json.RawMessage(`{"text":"input"}`)}}}
			plan := schema.Message{Role: schema.RoleAssistant, Content: tt.plan, ToolCallID: "discard", ToolCalls: []schema.ToolCall{{ID: "P", Name: "forbidden"}}}
			requests, actions, executions, refreshes := 0, 0, 0, 0
			var want []schema.Message
			model := providerFunc(func(history []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
				requests++
				if requests == 1 {
					if len(history) != 2 || history[0].Role != schema.RoleSystem || !reflect.DeepEqual(history[1], schema.Message{Role: schema.RoleUser, Content: "input"}) {
						t.Fatalf("initial history=%#v", history)
					}
					want = append([]schema.Message(nil), history...)
				}
				if !reflect.DeepEqual(history, want) {
					t.Fatalf("request %d history=%#v want=%#v", requests, history, want)
				}
				if tt.enabled && requests%2 == 1 {
					if defs != nil {
						t.Fatalf("Thinking request %d tools=%#v, want nil", requests, defs)
					}
					if plan.Content != "" {
						want = append(want, schema.Message{Role: schema.RoleAssistant, Content: plan.Content})
					}
					return &plan, nil
				}
				actions++
				record := action
				if actions == 2 {
					record = assistant("done")
				}
				if tt.enabled && tt.plan != "" {
					want = want[:len(want)-1]
					record.Content = tt.plan + "\n" + record.Content
				}
				want = append(want, record)
				if !reflect.DeepEqual(defs, []schema.ToolDefinition{{Name: "echo", Description: strings.Repeat("round", actions)}}) {
					t.Fatalf("Action %d tools=%#v", actions, defs)
				}
				if actions == 1 {
					want = append(want, schema.Message{Role: schema.RoleUser, Content: "observed", ToolCallID: "A"})
					return &action, nil
				}
				return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
			})
			registry := registryStub{
				definitions: func() []schema.ToolDefinition {
					refreshes++
					return []schema.ToolDefinition{{Name: "echo", Description: strings.Repeat("round", refreshes)}}
				},
				execute: func(_ context.Context, call schema.ToolCall) schema.ToolResult {
					executions++
					if !reflect.DeepEqual(call, action.ToolCalls[0]) {
						t.Fatalf("unexpected call=%#v", call)
					}
					return schema.ToolResult{ToolCallID: call.ID, Output: "observed"}
				},
			}
			e := NewAgentEngine(model, registry, "/work", tt.enabled, false)
			var output bytes.Buffer
			s := fresh(e.DefaultDir())
			if err := e.Handle(context.Background(), s, "input", &messageRecorder{&output}); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(s.GetWorkingMemory(0), want[1:]) {
				t.Fatal(s.GetWorkingMemory(0))
			}
			wantRequests := 2
			if tt.enabled {
				wantRequests = 4
			}
			if requests != wantRequests || actions != 2 || executions != 1 || refreshes != 2 || output.String() != "working\ndone\n" {
				t.Fatalf("requests=%d actions=%d executions=%d refreshes=%d output=%q", requests, actions, executions, refreshes, output.String())
			}
		})
	}
}

func TestPlanningStageErrors(t *testing.T) {
	for _, stage := range []string{"Thinking", "Action"} {
		t.Run(stage, func(t *testing.T) {
			cause := errors.New("generation failed")
			requests, executions := 0, 0
			e := NewAgentEngine(providerFunc(func(_ []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
				requests++
				if stage == "Action" && requests == 1 {
					return &schema.Message{Role: schema.RoleAssistant, Content: "plan"}, nil
				}
				return nil, cause
			}), registryStub{execute: func(context.Context, schema.ToolCall) schema.ToolResult {
				executions++
				return schema.ToolResult{}
			}}, "/work", true, false)
			err := e.Handle(context.Background(), fresh(e.DefaultDir()), "input", nil)
			wantRequests := 1
			if stage == "Action" {
				wantRequests = 2
			}
			if !errors.Is(err, cause) || !strings.Contains(err.Error(), stage) || requests != wantRequests || executions != 0 {
				t.Fatalf("stage=%s err=%v requests=%d executions=%d", stage, err, requests, executions)
			}
		})
	}
}

func (registryStub) Register(tools.BaseTool) {}

type recordingRegistry struct {
	tools.Registry
	results []schema.ToolResult
}

func (r *recordingRegistry) Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult {
	result := r.Registry.Execute(ctx, call)
	r.results = append(r.results, result)
	return result
}
func TestRealDispatchAndBudget(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/hello.txt", []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for _, ninth := range []bool{false, true} {
		r := &recordingRegistry{Registry: tools.NewRegistry()}
		r.Register(reader)
		rounds := 0
		model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
			rounds++
			if rounds == 1 {
				calls := []schema.ToolCall{{ID: "F", Name: "missing"}, {ID: "G", Name: "read_file", Arguments: json.RawMessage(`{"path":"hello.txt"}`)}}
				for _, id := range []string{"3", "4", "5", "6", "7", "8"} {
					calls = append(calls, schema.ToolCall{ID: id, Name: "read_file", Arguments: json.RawMessage(`{}`)})
				}
				return &schema.Message{Role: schema.RoleAssistant, ToolCalls: calls}, nil
			}
			if rounds != 2 || len(r.results) != 8 || len(h) != 12 {
				t.Fatal("dispatch count", rounds, len(r.results))
			}
			checkReminder(t, h[len(h)-1], "read_file")
			for i, id := range []string{"F", "G", "3", "4", "5", "6", "7", "8"} {
				got := r.results[i]
				msg := h[3+i]
				if got.ToolCallID != id || got.IsError != (id != "G") || got.Output == "" || id == "G" && got.Output != "ok" || msg.Role != schema.RoleUser || msg.ToolCallID != id || msg.Content != got.Output {
					t.Fatal(got, msg)
				}
			}
			reply := &schema.Message{Role: schema.RoleAssistant, Content: "done"}
			if ninth {
				reply.ToolCalls = []schema.ToolCall{{ID: "9", Name: "read_file"}}
			}
			return reply, nil
		})
		e := NewAgentEngine(model, r, dir, false, false)
		err := e.Handle(t.Context(), fresh(e.DefaultDir()), "test", nil)
		if rounds != 2 || len(r.results) != 8 || (err != nil) != ninth || ninth && !strings.Contains(err.Error(), "limit") {
			t.Fatal(rounds, len(r.results), err)
		}
	}
}

type messageRecorder struct{ *bytes.Buffer }

func (*messageRecorder) OnThinking(context.Context)                         {}
func (*messageRecorder) OnToolCall(context.Context, string, string)         {}
func (*messageRecorder) OnToolResult(context.Context, string, string, bool) {}
func (r *messageRecorder) OnMessage(_ context.Context, text string)         { r.WriteString(text + "\n") }

func TestWorkspaceSnapshotPerRun(t *testing.T) {
	for _, thinking := range []bool{false, true} {
		t.Run(map[bool]string{false: "action", true: "thinking"}[thinking], func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(dir+"/.claw/skills", 0700); err != nil {
				t.Fatal(err)
			}
			versions := []struct{ rules, body string }{
				{"V1", "body-one"}, {"V2", "body-two"}, {"V2", "body-three"},
			}
			update := func(i int) {
				t.Helper()
				v := versions[i]
				if i == 0 || v.rules != versions[i-1].rules {
					if err := os.WriteFile(dir+"/AGENTS.md", []byte("rule-"+v.rules), 0600); err != nil {
						t.Fatal(err)
					}
				}
				data := "---\nname: demo\ndescription: skill-" + v.rules + "\n---\n" + v.body
				if err := os.WriteFile(dir+"/.claw/skills/SKILL.md", []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			update(0)
			loads := 0
			var histories [][]schema.Message
			model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
				histories = append(histories, append([]schema.Message(nil), h...))
				if len(histories) == 1 && loads < len(versions) {
					update(loads)
				}
				reply := &schema.Message{Role: schema.RoleAssistant, Content: "ok"}
				if len(defs) > 0 && len(h) <= 3 {
					reply.ToolCalls = []schema.ToolCall{{ID: "id", Name: "demo"}}
				}
				return reply, nil
			})
			reg := registryStub{
				definitions: func() []schema.ToolDefinition { return []schema.ToolDefinition{{Name: "demo"}} },
				execute:     func(context.Context, schema.ToolCall) schema.ToolResult { return schema.ToolResult{Output: "result"} },
			}
			e := NewAgentEngine(model, reg, dir, thinking, false)
			build := e.buildPrompt
			e.buildPrompt = func(dir string, mode bool) schema.Message { loads++; return build(dir, mode) }
			roundSize := 1
			if thinking {
				roundSize = 2
			}
			for i, input := range []string{"say \"hello\"\nnext", "", "refresh"} {
				histories = nil
				if err := e.Handle(t.Context(), fresh(e.DefaultDir()), input, nil); err != nil {
					t.Fatal(err)
				}
				if loads != i+1 || len(histories) != 2*roundSize {
					t.Fatalf("loads=%d calls=%d", loads, len(histories))
				}
				for j, h := range histories {
					if len(h) < 2 || h[0].Role != schema.RoleSystem || !reflect.DeepEqual(h[1], schema.Message{Role: schema.RoleUser, Content: input}) || !reflect.DeepEqual(h[:2], histories[0][:2]) {
						t.Fatalf("history %d: %#v", j, h)
					}
					for _, m := range h[1:] {
						if m.Role == schema.RoleSystem {
							t.Fatal("duplicate system")
						}
					}
					if j == roundSize && (h[len(h)-1].ToolCallID != "id" || h[len(h)-1].Content != "result") {
						t.Fatal("missing observation")
					}
				}
				content := histories[0][0].Content
				v := versions[i]
				want := "\n\nProject rules:\nrule-" + v.rules + "\n\nSkill: demo\nDescription: skill-" + v.rules + "\n" + v.body
				if !strings.HasSuffix(content, want) || strings.Count(content, "body-") != 1 {
					t.Fatal(content)
				}
			}
		})
	}
}

func TestPlanModeThinkingSummary(t *testing.T) {
	dir := t.TempDir()
	s := fresh(dir)
	thought := strings.Repeat("核对", 100)
	action := assistant(" result ")
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		if !strings.Contains(h[0].Content, "PLAN.md") {
			t.Fatal("missing plan mode")
		}
		if len(h) == 2 {
			return &schema.Message{Role: schema.RoleAssistant, Content: thought}, nil
		}
		if len(h) != 3 || h[2].Content != thought || len(s.GetWorkingMemory(0)) != 1 {
			t.Fatal(h)
		}
		return &action, nil
	})
	reporter := &traceReporter{}
	if err := NewAgentEngine(model, tools.NewRegistry(), dir, true, true).Handle(t.Context(), s, "test", reporter); err != nil {
		t.Fatal(err)
	}
	got := s.GetWorkingMemory(0)
	if len(got) != 2 || got[1].Content != preview(thought)+"\n result " || action.Content != " result " || !reflect.DeepEqual(reporter.events, []string{"thinking", " result "}) {
		t.Fatal(got, reporter.events)
	}
}
func (registryStub) Use(tools.MiddlewareFunc) {}
