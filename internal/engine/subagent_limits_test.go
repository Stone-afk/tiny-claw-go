package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestSubagentRounds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reads int
		want  string
		err   error
	}{
		{"answer", 9, "done", nil}, {"limit", 10, "", ErrTurnLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, reads := 0, 0
			model := providerFunc(func(_ []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
				calls++
				if calls > tc.reads {
					return subReply("done"), nil
				}
				return subReply("", missingRead("R")), nil
			})
			reg := registryStub{execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
				reads++
				return schema.ToolResult{ToolCallID: c.ID, Output: "ok"}
			}}
			e := NewAgentEngine(model, nil, "", true, true)
			e.MaxTurns = 1
			out, err := e.RunSub(t.Context(), "find", reg, nil)
			if !errors.Is(err, tc.err) || out != tc.want || calls != 10 || reads != tc.reads || e.MaxTurns != 1 {
				t.Fatal(out, err, calls, reads)
			}
		})
	}
}

func TestSubagentBudget(t *testing.T) {
	for _, tc := range []struct {
		name          string
		budget, calls int
	}{
		{"initial", 1, 0}, {"still too large", 800, 1}, {"compacted", 2048, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			reg := registryStub{execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
				return schema.ToolResult{ToolCallID: c.ID, Output: strings.Repeat("x", 4000)}
			}}
			model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
				calls++
				if session.EstimateBytes(h) > tc.budget {
					t.Fatal("oversized request")
				}
				if calls == 1 {
					return subReply("", missingRead("R")), nil
				}
				if last := h[len(h)-1]; last.ToolCallID != "R" || !strings.Contains(last.Content, "截断") {
					t.Fatal(last)
				}
				return subReply("ok"), nil
			})
			e := NewAgentEngine(model, nil, "", false, false)
			e.MaxRequestBytes = tc.budget
			out, err := e.RunSub(t.Context(), "find", reg, nil)
			if calls != tc.calls {
				t.Fatalf("Generate calls = %d, want %d (RunSub error: %v)", calls, tc.calls, err)
			}
			if calls == 2 {
				if err != nil || out != "ok" {
					t.Fatal(out, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "budget") {
				t.Fatal(err)
			}
		})
	}
}

func TestSubagentProviderFailure(t *testing.T) {
	failure := errors.New("unavailable")
	for _, tc := range []struct {
		name  string
		reply *schema.Message
		err   error
	}{
		{"nil", nil, nil}, {"role", &schema.Message{Role: schema.RoleUser}, nil}, {"error", subReply("ignored"), failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
				calls++
				return tc.reply, tc.err
			})
			out, err := NewAgentEngine(model, nil, "", false, false).RunSub(t.Context(), "find", tools.NewRegistry(), nil)
			if err == nil || out != "" || calls != 1 || (tc.err != nil && !errors.Is(err, tc.err)) {
				t.Fatal(out, err, calls)
			}
		})
	}
}

func TestSubagentCancelBeforeGenerate(t *testing.T) {
	e := NewAgentEngine(providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
		t.Fatal("generated after cancel")
		return nil, nil
	}), nil, "", false, false)
	for _, early := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		if early {
			cancel()
		}
		reg := registryStub{definitions: func() []schema.ToolDefinition { cancel(); return nil }}
		_, err := e.RunSub(ctx, "find", reg, nil)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestSubagentCancelJoinsReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started, finished := make(chan string, 2), make(chan string, 2)
		release := make(chan struct{})
		reg := registryStub{execute: func(ctx context.Context, c schema.ToolCall) schema.ToolResult {
			started <- c.ID
			<-ctx.Done()
			<-release
			finished <- c.ID
			return schema.ToolResult{ToolCallID: c.ID, IsError: true}
		}}
		calls := 0
		model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
			calls++
			return subReply("", missingRead("A"), missingRead("B")), nil
		})
		done := make(chan error, 1)
		go func() {
			_, err := NewAgentEngine(model, nil, "", false, false).RunSub(ctx, "find", reg, nil)
			done <- err
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if len(started) != 2 || len(done) != 0 {
			t.Error("did not wait for both reads")
		}
		close(release)
		if err := <-done; !errors.Is(err, context.Canceled) || len(finished) != 2 || calls != 1 {
			t.Fatal(err, len(finished), calls)
		}
	})
}
