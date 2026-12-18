package engine

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestSessionRunOrdering(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		var m session.SessionManager
		a, b := m.GetOrCreate("A", ""), m.GetOrCreate("B", "")
		model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
			q := h[len(h)-1].Content
			switch q {
			case "first":
				<-gate
			case "fail":
				return nil, errors.New("failed")
			case "second":
				if !reflect.DeepEqual(h[1:], []schema.Message{user("first"), assistant("first!"), user("second")}) {
					t.Error(h)
				}
			}
			reply := assistant(q + "!")
			return &reply, nil
		})
		e := NewAgentEngine(model, tools.NewRegistry(), "", false, false)
		done := make(chan error, 3)
		submit := func(s *session.Session, q string) {
			run := e.Enqueue(t.Context(), s, q, nil)
			go func() { done <- run() }()
		}
		submit(a, "first")
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		skip := e.Enqueue(ctx, a, "skip", nil)
		submit(a, "second")
		cancel()
		if !errors.Is(skip(), context.Canceled) {
			t.Fatal("waiting cancellation")
		}
		submit(b, "other")
		synctest.Wait()
		if len(done) != 1 || !reflect.DeepEqual(a.GetWorkingMemory(0), []schema.Message{user("first")}) || !reflect.DeepEqual(b.GetWorkingMemory(0), []schema.Message{user("other"), assistant("other!")}) {
			t.Error("interleaved or blocked")
		}
		close(gate)
		for range 3 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if e.Enqueue(t.Context(), a, "fail", nil)() == nil || e.Enqueue(t.Context(), a, "retry", nil)() != nil {
			t.Fatal("failure recovery")
		}
		if !reflect.DeepEqual(a.GetWorkingMemory(0), []schema.Message{user("first"), assistant("first!"), user("second"), assistant("second!"), user("fail"), user("retry"), assistant("retry!")}) {
			t.Fatal(a.GetWorkingMemory(0))
		}
	})
}
