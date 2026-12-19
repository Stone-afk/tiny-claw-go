package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type delegationScript func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error)

func (f delegationScript) Generate(_ context.Context, h []schema.Message, d []schema.ToolDefinition) (*schema.Message, error) {
	return f(h, d)
}

func TestPlanSubagent(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "work")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	inside := filepath.Join(dir, "inside")
	for path, value := range map[string]string{inside: "safe", outside: "private"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../outside", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	attempts := []schema.ToolCall{
		{ID: "W", Name: "write_file", Arguments: []byte(`{"path":"inside","content":"bad"}`)},
		{ID: "E", Name: "edit_file", Arguments: []byte(`{"path":"inside","old_text":"safe","new_text":"bad"}`)},
		{ID: "B", Name: "bash", Arguments: []byte(`{"command":"echo bad"}`)},
		{ID: "D", Name: "spawn_subagent", Arguments: []byte(`{"task_prompt":"again"}`)},
	}
	for _, path := range []string{outside, "../outside", "link", "inside"} {
		args, err := json.Marshal(map[string]string{"path": path})
		if err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, schema.ToolCall{ID: path, Name: "read_file", Arguments: args})
	}
	for _, fail := range []bool{false, true} {
		parent := tools.NewRegistry()
		parent.Register(weatherTool{})
		if len(parent.GetAvailableTools()) != 1 {
			t.Fatal("ordinary entry gained tools")
		}
		other := &session.Session{}
		otherTracker := observability.NewCostTracker(delegationScript(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
			return &schema.Message{Role: schema.RoleAssistant, Content: "other", Usage: schema.NewUsage(100, 20)}, nil
		}), "deepseek-flash", other)
		otherDone := make(chan error, 1)
		step := 0
		failure := errors.New("model failed")
		model := delegationScript(func(h []schema.Message, d []schema.ToolDefinition) (*schema.Message, error) {
			step++
			reply := &schema.Message{Role: schema.RoleAssistant, Usage: schema.NewUsage(int64(step), 1)}
			switch step {
			case 1:
				if len(d) != 5 {
					t.Fatal(d)
				}
				reply.ToolCalls = []schema.ToolCall{{ID: "delegate", Name: "spawn_subagent", Arguments: []byte(`{"task_prompt":"check"}`)}}
			case 2, 3:
				if len(d) != 1 || d[0].Name != "read_file" {
					t.Fatal(d)
				}
				if step == 2 {
					go func() {
						_, err := otherTracker.Generate(t.Context(), nil, nil)
						otherDone <- err
					}()
					reply.Content = "child-private"
					reply.ToolCalls = attempts
					break
				}
				if len(h) != 3+len(attempts) {
					t.Fatal(h)
				}
				for i, c := range attempts {
					obs := h[3+i]
					want := "unknown tool"
					if c.Name == "read_file" {
						want = "tool execution failed"
					}
					if c.ID == "inside" {
						want = "safe"
					}
					if obs.ToolCallID != c.ID || obs.Content != want {
						t.Fatal(c, obs)
					}
				}
				reply.Content = "checked"
			case 4:
				last := h[len(h)-1]
				for _, msg := range h {
					if strings.Contains(msg.Content, "child-private") {
						t.Fatal("child leaked into parent")
					}
				}
				if last.ToolCallID != "delegate" || last.Content != "checked" {
					t.Fatal(last)
				}
				if fail {
					return nil, failure
				}
				reply.Content = "ok"
			default:
				t.Fatal(step)
			}
			return reply, nil
		})
		s := terminalSession(dir)
		tracker := observability.NewCostTracker(model, "deepseek-flash", s)
		reports := 0
		tracker.Report = func(c observability.Call) {
			reports++
			if strings.Contains(c.String(), "child-private") {
				t.Error("private content in metrics")
			}
		}
		err := withPlanEngine(dir, tracker, parent, func(e *engine.AgentEngine) error {
			return e.Handle(t.Context(), s, "check", nil)
		})
		if step >= 2 {
			if err := <-otherDone; err != nil {
				t.Fatal(err)
			}
			if got := other.UsageSnapshot(); got.PromptTokens != 100 || got.CompletionTokens != 20 || math.Abs(got.CNY-0.000018) > 1e-12 {
				t.Fatal(got)
			}
		}
		in, out := int64(10), int64(4)
		if fail {
			in, out = 6, 3
		}
		if got := s.UsageSnapshot(); reports != 4 || got.PromptTokens != in || got.CompletionTokens != out || math.Abs(got.CNY-float64(in+out)*0.15e-6) > 1e-12 {
			t.Fatal(reports, got)
		}
		if step != 4 || fail != errors.Is(err, failure) || (!fail && err != nil) {
			t.Fatal(step, err)
		}
		if got := parent.Execute(t.Context(), attempts[len(attempts)-1]); !got.IsError {
			t.Fatal("reader left open")
		}
		for path, want := range map[string]string{inside: "safe", outside: "private"} {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != want {
				t.Fatal(path, err, string(data))
			}
		}
	}
}
