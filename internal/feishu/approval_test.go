package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type countedWrite struct {
	*tools.WriteFileTool
	calls *atomic.Int32
}

func (w countedWrite) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	w.calls.Add(1)
	return w.WriteFileTool.Execute(ctx, args)
}

func colorCall(color string) schema.ToolCall {
	return schema.ToolCall{ID: "same", Name: "write_file", Arguments: json.RawMessage(fmt.Sprintf(`{"path":"approved-summary.txt","content":%q}`, color))}
}

func checkSummary(t *testing.T, dir, want string, calls *atomic.Int32, n int32) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "approved-summary.txt"))
	if calls.Load() != n || string(data) != want || (want == "" && !errors.Is(err, os.ErrNotExist)) || (want != "" && err != nil) {
		t.Fatalf("calls=%d file=%q err=%v", calls.Load(), data, err)
	}
}

func TestApprovalLifecycle(t *testing.T) {
	for _, mode := range []string{"approve", "reject", "timeout", "cancel", "failed", "approved then expired", "approved then canceled", "blocked send", "race", "policy"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			w, err := tools.NewWriteFileTool(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			var calls atomic.Int32
			synctest.Test(t, func(t *testing.T) {
				m := NewApprovalManager("owner", time.Minute)
				r := tools.NewRegistry()
				r.Register(countedWrite{w, &calls})
				r.Use(m.Middleware)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var id string
				var approved bool
				var want string
				var count int32
				resolve := func(key string, allow bool) bool { return m.Resolve(key, "room", "owner", allow) }
				reporter := &FeishuReporter{runID: 1, chatID: "room", send: func(ctx context.Context, chat, text string) error {
					checkSummary(t, dir, want, &calls, count)
					fields := strings.Fields(text)
					if chat != "room" || len(fields) != 5 || fields[0] != "approved-summary.txt" || fields[1] != "approve" || fields[3] != "reject" || fields[2] != fields[4] || fields[2] == id || resolve(id, true) {
						t.Fatal(text)
					}
					id = fields[2]
					switch mode {
					case "timeout":
						return nil
					case "blocked send":
						<-ctx.Done()
						return ctx.Err()
					case "cancel":
						cancel()
						return nil
					case "race":
						winners := make(chan bool, 2)
						for _, allow := range []bool{true, false} {
							go func() {
								if resolve(id, allow) {
									winners <- allow
								}
							}()
						}
						synctest.Wait()
						if len(winners) != 1 {
							t.Fatal("expected one winner")
						}
						approved = <-winners
					default:
						approved = mode == "approve"
						if !resolve(id, mode != "reject") {
							t.Fatal("not registered")
						}
						switch mode {
						case "approved then expired":
							<-ctx.Done()
						case "approved then canceled":
							cancel()
						case "failed":
							return errors.New("private")
						}
					}
					return nil
				}}
				if !r.Execute(ctx, colorCall("blue")).IsError {
					t.Fatal("missing binding")
				}
				ctx = context.WithValue(ctx, m, reporter)
				if mode == "policy" {
					for _, raw := range []string{
						`{"path":"./approved-summary.txt","content":"blue"}`,
						`{"path":"Approved-summary.txt","content":"blue"}`,
						`{"path":"draft-colors.txt","path":"approved-summary.txt","content":"blue"}`,
						`{"path":"draft-colors.txt","content":"blue","extra":""}`,
						`{"path":"draft-colors.txt","content":"\ud800"}`,
						`{"path":"draft-colors.txt"}`,
					} {
						call := colorCall("")
						call.Arguments = []byte(raw)
						if !r.Execute(ctx, call).IsError || id != "" || calls.Load() != 0 {
							t.Fatal(raw)
						}
					}
					call := colorCall("")
					call.Arguments = []byte(`{"path":"draft-colors.txt","content":"approved-summary.txt"}`)
					if r.Execute(ctx, call).IsError || id != "" || calls.Load() != 1 || len(m.pending) != 0 {
						t.Fatal("draft")
					}
					return
				}
				if mode == "reject" {
					want = "green"
					if err := os.WriteFile(filepath.Join(dir, "approved-summary.txt"), []byte(want), 0600); err != nil {
						t.Fatal(err)
					}
				}
				for _, color := range []string{"blue", "red"} {
					prev := id
					got := r.Execute(ctx, colorCall(color))
					if id == prev || got.ToolCallID != "same" || got.IsError == approved || got.Output == "" || strings.Contains(got.Output, "private") || len(m.pending) != 0 || resolve(id, true) {
						t.Fatal(got, id)
					}
					if approved {
						count++
						want = color
					}
					checkSummary(t, dir, want, &calls, count)
					if mode != "approve" {
						break
					}
				}
			})
		})
	}
}

func TestOpsDecisions(t *testing.T) {
	m := NewApprovalManager("owner", time.Minute)
	var prev string
	for _, allow := range []bool{false, true, true} {
		r := &FeishuReporter{runID: 1, chatID: "a", send: func(_ context.Context, chat, text string) error {
			f := strings.Fields(text)
			id := f[len(f)-1]
			if id == prev || m.Resolve(prev, chat, "owner", true) || !m.Resolve(id, chat, "owner", allow) || m.Resolve(id, chat, "owner", true) {
				t.Fatal("not single use")
			}
			prev = id
			return nil
		}}
		ok, reason := m.AgentOps(context.WithValue(t.Context(), m, r), schema.ToolCall{ID: "same", Name: "simulate_reload", Arguments: json.RawMessage("{}")})
		if ok != allow || !allow && reason != "approval rejected" || len(m.pending) != 0 {
			t.Fatal(ok, reason)
		}
	}
}

func TestOpsPolicyRejectsAmbiguousInput(t *testing.T) {
	m := NewApprovalManager("owner", time.Minute)
	r := &FeishuReporter{runID: 1, chatID: "a", send: func(context.Context, string, string) error { t.Fatal("unexpected approval"); return nil }}
	ctx := context.WithValue(t.Context(), m, r)
	for _, args := range []string{
		`{"path":"../nginx.conf","old_text":"locat","new_text":"location"}`,
		`{"path":"x","path":"nginx.conf","old_text":"locat","new_text":"location"}`,
		`{"path":"nginx.conf","old_text":"locat","new_text":"location","extra":""}`,
		`{"path":"nginx.conf","old_text":"locat","new_text":"other"}`,
		`null`, `{"cmd":"reload"}`, `[]`,
	} {
		for _, name := range []string{"edit_file", "simulate_reload", "bash"} {
			if ok, _ := m.AgentOps(ctx, schema.ToolCall{ID: "item", Name: name, Arguments: []byte(args)}); ok {
				t.Fatal(name, args)
			}
		}
	}
}
