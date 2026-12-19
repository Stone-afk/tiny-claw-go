package feishu

import (
	"context"
	"io"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestApprovalRouting(t *testing.T) {
	dirs := map[string]string{"a": t.TempDir(), "b": t.TempDir()}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		m := NewApprovalManager("owner", time.Minute)
		counts := map[string]*atomic.Int32{dirs["a"]: {}, dirs["b"]: {}}
		open := func(dir string) (tools.Registry, io.Closer, error) {
			w, err := tools.NewWriteFileTool(dir)
			if err != nil {
				return nil, nil, err
			}
			r := tools.NewRegistry()
			r.Register(countedWrite{w, counts[dir]})
			r.Use(m.Middleware)
			return r, w, nil
		}
		var mu sync.Mutex
		var requests []string
		model := modelFunc(func(_ context.Context, h []schema.Message) (*schema.Message, error) {
			last := h[len(h)-1]
			mu.Lock()
			defer mu.Unlock()
			requests = append(requests, last.Content)
			for _, msg := range h {
				if strings.Contains(msg.Content, "approve ") || strings.Contains(msg.Content, "reject ") {
					t.Error("control message in history")
				}
			}
			reply := &schema.Message{Role: schema.RoleAssistant, Content: "done"}
			if last.Content == "blue" || last.Content == "red" {
				reply.Content = ""
				reply.ToolCalls = []schema.ToolCall{colorCall(last.Content)}
			} else if last.Content != "next" && last.ToolCallID != "same" {
				t.Errorf("unexpected message %+v", last)
			}
			return reply, nil
		})
		ids := map[string]string{}
		send := func(_ context.Context, chat, text string) error {
			if strings.HasPrefix(text, "approved-summary.txt ") {
				mu.Lock()
				defer mu.Unlock()
				if ids[chat] != "" {
					t.Error("duplicate notice")
				}
				ids[chat] = strings.Fields(text)[2]
			}
			return nil
		}
		bot, err := NewApprovalBot(ctx, "test-token", "", time.Hour, engine.NewWorkspaceEngine(model, open, false, false), send, dirs, m)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		defer bot.Wait()
		defer cancel()
		for _, chat := range []string{"a", "b"} {
			post(bot, event(chat, map[string]string{"a": "blue", "b": "red"}[chat]))
			synctest.Wait()
			if ids[chat] == "" {
				t.Fatal("missing notice", chat)
			}
			a := m.pending[ids[chat]]
			if a == nil || a.run.chatID != chat || a.run.runID == 0 || a.call.ID != "same" || a.call.Name != "write_file" || string(a.call.Arguments) != string(colorCall(requests[len(requests)-1]).Arguments) {
				t.Fatal("wrong pending binding")
			}
			checkSummary(t, dirs[chat], "", counts[dirs[chat]], 0)
		}
		if ids["a"] == ids["b"] {
			t.Fatal("shared ID")
		}
		post(bot, event("a", "next"))
		invalidDecisions(bot, ids["a"])
		synctest.Wait()
		if len(m.pending) != 2 || !reflect.DeepEqual(requests, []string{"blue", "red"}) {
			t.Fatal(requests)
		}
		post(bot, decisionEvent("b", "owner", " approve\t"+ids["b"]))
		post(bot, decisionEvent("b", "owner", "reject "+ids["b"]))
		synctest.Wait()
		checkSummary(t, dirs["b"], "red", counts[dirs["b"]], 1)
		checkSummary(t, dirs["a"], "", counts[dirs["a"]], 0)
		if len(requests) != 3 || requests[2] != "approved-summary.txt" {
			t.Fatal(requests)
		}
		post(bot, decisionEvent("a", "owner", "reject "+ids["a"]))
		synctest.Wait()
		post(bot, decisionEvent("a", "owner", "approve "+ids["a"]))
		bot.Wait()
		checkSummary(t, dirs["a"], "", counts[dirs["a"]], 0)
		if len(m.pending) != 0 || len(requests) != 5 || !strings.Contains(requests[3], "approval rejected") || requests[4] != "next" {
			t.Fatal(requests)
		}
		// Let another request expire, then replay its command through the SDK.
		delete(ids, "a")
		post(bot, event("a", "blue"))
		synctest.Wait()
		if ids["a"] == "" {
			t.Fatal("missing timeout notice")
		}
		time.Sleep(time.Minute)
		bot.Wait()
		post(bot, decisionEvent("a", "owner", "approve "+ids["a"]))
		bot.Wait()
		checkSummary(t, dirs["a"], "", counts[dirs["a"]], 0)
		if len(m.pending) != 0 || len(requests) != 7 || !strings.Contains(requests[6], "expired") {
			t.Fatal(requests)
		}
	})
}

func TestOpsCleanup(t *testing.T) {
	for _, mode := range []string{"cancel", "expire", "send failure", "race"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := NewApprovalManager("owner", time.Minute)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				call := schema.ToolCall{ID: "same", Name: "simulate_reload", Arguments: []byte("{}")}
				var id string
				var won atomic.Int32
				var approved atomic.Bool
				r := &FeishuReporter{runID: 1, chatID: "a", send: func(_ context.Context, chat, text string) error {
					f := strings.Fields(text)
					id = f[len(f)-1]
					if m.Resolve(id, "b", "owner", true) || m.Resolve(id, chat, "wrong", true) {
						t.Error("foreign decision")
					}
					if ok, reason := m.AgentOps(ctx, call); ok || reason != "approval already pending" {
						t.Error(reason)
					}
					switch mode {
					case "cancel":
						cancel()
					case "send failure":
						if !m.Resolve(id, chat, "owner", true) {
							t.Error("early reply")
						}
						return context.Canceled
					case "race":
						for _, decision := range []bool{true, false} {
							go func() {
								if m.Resolve(id, chat, "owner", decision) {
									won.Add(1)
									approved.Store(decision)
								}
							}()
						}
						synctest.Wait()
					}
					return nil
				}}
				ctx = context.WithValue(ctx, m, r)
				ok, reason := m.AgentOps(ctx, call)
				if id == "" || ok != approved.Load() || !ok && reason == "" || mode == "race" && won.Load() != 1 || m.Resolve(id, "a", "owner", true) || len(m.pending)+len(m.activeCalls) != 0 {
					t.Fatal(ok, reason)
				}
			})
		})
	}
}
