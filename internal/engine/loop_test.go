package engine

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestActionBatch(t *testing.T) {
	const read = "read_file"
	for _, tc := range []struct {
		name     string
		names    []string
		parallel bool
	}{
		{"zero", nil, false},
		{"single", []string{read}, false},
		{"reverse_completion_B_error", []string{read, read, read}, true},
		{"mixed_write", []string{read, read, "write_file", read}, false},
		{"edit", []string{read, "edit_file", read}, false},
		{"command", []string{read, "bash", read}, false},
		{"unknown", []string{read, "unknown", read}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				type key struct{}
				ctx, cancel := context.WithCancel(context.WithValue(t.Context(), key{}, "value"))
				defer cancel()
				action := schema.Message{Role: schema.RoleAssistant}
				gates := make(map[string]chan struct{})
				want := []schema.Message{}
				for i, name := range tc.names {
					id := string(rune('A' + i))
					action.ToolCalls = append(action.ToolCalls, schema.ToolCall{ID: id, Name: name})
					gates[id] = make(chan struct{})
					content := "result " + id
					if id == "B" && tc.parallel {
						content = "file missing"
					}
					want = append(want, schema.Message{Role: schema.RoleUser, ToolCallID: id, Content: content})
				}
				started := make(chan string, len(gates))
				registry := registryStub{execute: func(got context.Context, call schema.ToolCall) schema.ToolResult {
					if got.Done() != ctx.Done() || got.Value(key{}) != "value" {
						t.Error("context changed")
					}
					started <- call.ID
					select {
					case <-gates[call.ID]:
					case <-ctx.Done():
						return schema.ToolResult{IsError: true}
					}
					if tc.parallel && call.ID == "B" {
						return schema.ToolResult{Output: "file missing", IsError: true}
					}
					return schema.ToolResult{Output: "result " + call.ID}
				}}
				rounds := 0
				model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
					rounds++
					if rounds == 1 {
						return &action, nil
					}
					if len(h) != 3+len(want) || !reflect.DeepEqual(h[2], action) || !reflect.DeepEqual(h[3:], want) {
						t.Errorf("unexpected history: %+v", h)
					}
					return &schema.Message{Role: schema.RoleAssistant}, nil
				})
				done := make(chan error, 1)
				s := fresh("")
				go func() { done <- NewAgentEngine(model, registry, "", false, false).Handle(ctx, s, "prompt", nil) }()
				synctest.Wait()
				if tc.parallel {
					seen := map[string]bool{}
					for len(started) > 0 {
						seen[<-started] = true
					}
					if !seen["A"] || !seen["B"] || !seen["C"] {
						t.Fatalf("started before release: %v", seen)
					}
				}
				for i := range want {
					if rounds != 1 || len(done) != 0 {
						t.Fatal("advanced before join")
					}
					id := want[i].ToolCallID
					if tc.parallel {
						id = want[len(want)-1-i].ToolCallID
					} else if len(started) != 1 || <-started != id {
						t.Fatalf("expected only %s to start", id)
					}
					close(gates[id])
					// Let the released Execute return before opening the next gate.
					synctest.Wait()
				}
				if len(done) != 1 {
					t.Fatal("Run did not finish")
				}
				expected := append([]schema.Message{user("prompt"), action}, want...)
				if len(want) > 0 {
					expected = append(expected, assistant(""))
				}
				if !reflect.DeepEqual(s.GetWorkingMemory(0), expected) {
					t.Fatalf("stored batch: %+v", s.GetWorkingMemory(0))
				}
				if err := <-done; err != nil || rounds != 1+min(1, len(want)) {
					t.Fatalf("rounds=%d err=%v", rounds, err)
				}
			})
		})
	}
}

func TestBatchExit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		count   int
		wantErr string
	}{
		{"cancel", 3, "context canceled"},
		{"invalid", 2, "requires an ID"},
		{"limit", 8, "tool call limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var batch []schema.ToolCall
				for i := 0; i < tc.count; i++ {
					batch = append(batch, schema.ToolCall{ID: string(rune('A' + i)), Name: "read_file"})
				}
				switch tc.name {
				case "invalid":
					batch = append(batch, schema.ToolCall{Name: "read_file"}, schema.ToolCall{ID: "later", Name: "read_file"})
				case "limit":
					batch = append(batch, schema.ToolCall{ID: "ninth", Name: "read_file"})
				}
				rounds := 0
				model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
					rounds++
					return &schema.Message{Role: schema.RoleAssistant, ToolCalls: batch}, nil
				})
				started := make(chan string, len(batch))
				release := make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				registry := registryStub{execute: func(got context.Context, call schema.ToolCall) schema.ToolResult {
					started <- call.ID
					if tc.name == "cancel" {
						<-got.Done()
					}
					<-release
					return schema.ToolResult{}
				}}
				done := make(chan error, 1)
				s := fresh("")
				go func() { done <- NewAgentEngine(model, registry, "", false, false).Handle(ctx, s, "prompt", nil) }()
				synctest.Wait()
				if len(started) != tc.count {
					t.Fatalf("started %d, want %d", len(started), tc.count)
				}
				if tc.name == "cancel" {
					cancel()
					synctest.Wait()
				}
				if len(done) != 0 {
					t.Fatal("returned before workers finished")
				}
				unblock()
				synctest.Wait()
				if len(done) != 1 || rounds != 1 {
					t.Fatalf("done=%d rounds=%d", len(done), rounds)
				}
				if h := s.GetWorkingMemory(0); !reflect.DeepEqual(h, []schema.Message{user("prompt")}) {
					t.Fatalf("partial batch: %+v", h)
				}
				if err := <-done; err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want %s", err, tc.wantErr)
				}
			})
		})
	}
}

func TestPreCanceledSkipsPrompt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e := NewAgentEngine(providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
		t.Fatal("unexpected model request")
		return nil, nil
	}), registryStub{
		definitions: func() []schema.ToolDefinition { t.Fatal("unexpected tool lookup"); return nil },
		execute: func(context.Context, schema.ToolCall) schema.ToolResult {
			t.Error("unexpected tool execution")
			return schema.ToolResult{}
		},
	}, t.TempDir(), true, false)
	e.buildPrompt = func(string, bool) schema.Message { t.Fatal("unexpected prompt load"); return schema.Message{} }
	if err := e.Handle(ctx, fresh(e.DefaultDir()), "", nil); err != context.Canceled {
		t.Fatalf("got %v", err)
	}
}

func TestDuplicateCallIDRecovery(t *testing.T) {
	s := fresh("")
	call := schema.ToolCall{ID: "same", Name: "read_file"}
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		last := h[len(h)-1]
		reply := assistant("done")
		switch last.Content {
		case "first":
			reply.ToolCalls = []schema.ToolCall{call, call}
		case "retry":
			if !reflect.DeepEqual(h[1:], []schema.Message{user("first"), user("retry")}) {
				t.Errorf("ambiguous history: %+v", h)
			}
			reply.ToolCalls = []schema.ToolCall{call}
		}
		return &reply, nil
	})
	executed := make(chan struct{}, 3)
	reg := registryStub{execute: func(context.Context, schema.ToolCall) schema.ToolResult {
		executed <- struct{}{}
		return schema.ToolResult{Output: "read"}
	}}
	e := NewAgentEngine(model, reg, "", false, false)
	if err := e.Handle(t.Context(), s, "first", nil); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate ID error, got %v", err)
	}
	if len(executed) != 0 || !reflect.DeepEqual(s.GetWorkingMemory(0), []schema.Message{user("first")}) {
		t.Fatal("duplicate batch executed or entered history")
	}
	if err := e.Handle(t.Context(), s, "retry", nil); err != nil {
		t.Fatal(err)
	}
	if len(executed) != 1 || len(s.GetWorkingMemory(0)) != 5 {
		t.Fatal("could not reuse ID in next batch")
	}
}
