package engine

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/prompt"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func user(text string) schema.Message { return schema.Message{Role: schema.RoleUser, Content: text} }
func assistant(text string) schema.Message {
	return schema.Message{Role: schema.RoleAssistant, Content: text}
}

func TestSessionIsolation(t *testing.T) {
	var manager session.SessionManager
	var requests [][]schema.Message
	model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		requests = append(requests, slices.Clone(h))
		if len(defs) != 1 || defs[0].Name != "read_file" {
			t.Fatalf("definitions %v", defs)
		}
		last := h[len(h)-1]
		reply := assistant(last.Content)
		if last.ToolCallID == "" {
			reply.Content = ""
			for _, suffix := range []string{"1", "2"} {
				reply.ToolCalls = append(reply.ToolCalls, schema.ToolCall{ID: last.Content + suffix, Name: "read_file", Arguments: []byte(`{"path":"marker.txt"}`)})
			}
		}
		return &reply, nil
	})
	e := NewWorkspaceEngine(model, func(dir string) (tools.Registry, io.Closer, error) {
		r, err := tools.NewReadFileTool(dir)
		if err != nil {
			return nil, nil, err
		}
		reg := tools.NewRegistry()
		reg.Register(r)
		return reg, r, nil
	}, false, false)
	dirs := map[string]string{"A": t.TempDir(), "B": t.TempDir()}
	markers := map[string]string{"A": "海盐", "B": "梅子"}
	histories := map[string][]schema.Message{}
	for _, turn := range []string{"read", "again"} {
		for id, dir := range dirs {
			marker := markers[id]
			for name, content := range map[string]string{"AGENTS.md": "rule-" + id + turn, "marker.txt": marker} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s := manager.GetOrCreate(id, dir)
			if turn == "again" {
				s = manager.GetOrCreate(id, "wrong")
			}
			var out bytes.Buffer
			requests = nil
			q := turn + id
			if err := e.Handle(t.Context(), s, q, &messageRecorder{&out}); err != nil {
				t.Fatal(err)
			}
			h := append(histories[id], user(q))
			first := append([]schema.Message{prompt.Build(dir)}, h...)
			action := assistant("")
			var results []schema.Message
			for _, suffix := range []string{"1", "2"} {
				action.ToolCalls = append(action.ToolCalls, schema.ToolCall{ID: q + suffix, Name: "read_file", Arguments: []byte(`{"path":"marker.txt"}`)})
				results = append(results, schema.Message{Role: schema.RoleUser, Content: marker, ToolCallID: q + suffix})
			}
			h = append(append(h, action), results...)
			want := [][]schema.Message{first, append([]schema.Message{first[0]}, h...)}
			histories[id] = append(h, assistant(marker))
			if !reflect.DeepEqual(requests, want) || !reflect.DeepEqual(s.GetWorkingMemory(0), histories[id]) || out.String() != marker+"\n" {
				t.Fatalf("%s: requests=%+v history=%+v output=%q", q, requests, s.GetWorkingMemory(0), out.String())
			}
		}
	}
}

func TestRunWindow(t *testing.T) {
	var s session.Session
	s.Append(user("first"), user("second"),
		schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "old", Name: "read"}}},
		schema.Message{Role: schema.RoleUser, ToolCallID: "old", Content: "result"})
	for _, r := range "abcdefghijklmnop" {
		s.Append(user(string(r)))
	}
	var inputs [][]schema.Message
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		inputs = append(inputs, slices.Clone(h))
		reply := assistant("done")
		if len(inputs) == 1 {
			reply.ToolCalls = []schema.ToolCall{{ID: "x", Name: "unknown"}}
		}
		return &reply, nil
	})
	e := NewAgentEngine(model, tools.NewRegistry(), "", false, false)
	if err := e.Handle(t.Context(), &s, "q", nil); err != nil {
		t.Fatal(err)
	}
	full := s.GetWorkingMemory(0)
	if len(full) != 24 || len(inputs) != 2 {
		t.Fatalf("%v %v", full, inputs)
	}
	// The second window starts at result "old", whose call just fell out.
	for i, start := range []int{1, 4} {
		end := 21 + 2*i
		if !reflect.DeepEqual(inputs[i], append([]schema.Message{prompt.Build("")}, full[start:end]...)) {
			t.Fatal(inputs)
		}
	}
}

func fresh(dir string) *session.Session { return new(session.SessionManager).GetOrCreate("test", dir) }

func TestWorkspaceMismatch(t *testing.T) {
	e := NewAgentEngine(providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
		t.Fatal("model received mismatched workspace")
		return nil, nil
	}), tools.NewRegistry(), t.TempDir(), false, false)
	if err := e.Handle(t.Context(), fresh(t.TempDir()), "read", nil); err == nil {
		t.Fatal("accepted mismatched registry")
	}
}

func TestWindowStartsWithAssistant(t *testing.T) {
	dir := t.TempDir()
	s := fresh(dir)
	s.Append(user("old"), schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "pair", Name: "read_file"}}}, schema.Message{Role: schema.RoleUser, ToolCallID: "pair", Content: "result"})
	for range 17 {
		s.Append(user("next"))
	}
	before := s.GetWorkingMemory(0)
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		if h[1].Role != schema.RoleUser || h[1].ToolCallID != "" || len(h[2].ToolCalls) != 1 || h[2].ToolCalls[0].ID != h[3].ToolCallID || session.EstimateBytes(h) > 3000 {
			t.Fatal("invalid window", h)
		}
		reply := assistant("done")
		return &reply, nil
	})
	if err := NewAgentEngine(model, tools.NewRegistry(), dir, false, false).Handle(t.Context(), s, "task", nil); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, s.GetWorkingMemory(0)[:len(before)]) {
		t.Fatal("history changed")
	}
}
