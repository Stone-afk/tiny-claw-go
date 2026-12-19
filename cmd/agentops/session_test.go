package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/feishu"
	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestSessionIsolation(t *testing.T) {
	dirs := map[string]string{"a": fixture(t), "b": fixture(t)}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		approvals := feishu.NewApprovalManager("owner", time.Minute)
		out := map[string]chan string{"a": make(chan string, 24), "b": make(chan string, 24)}
		send := func(_ context.Context, chat, text string) error { out[chat] <- text; return nil }
		sessions := map[string]*session.Session{}
		var count atomic.Int64
		factory := func(s *session.Session) *engine.AgentEngine {
			sessions[s.ID] = s
			model := modelFunc(func(_ context.Context, h []schema.Message) *schema.Message {
				last := h[len(h)-1]
				if h[1].Content != s.ID {
					t.Error("foreign history")
				}
				var reply *schema.Message
				switch {
				case last.Content == s.ID:
					reply = propose("same", "edit_file", editArgs)
				case last.Content == "next":
					reply = message("queued")
				case last.ToolCallID == "same":
					reply = message("done " + s.ID)
				default:
					t.Error(last)
					return nil
				}
				if s.ID == "b" {
					reply.Usage = schema.NewUsage(20, 3)
				}
				return reply
			})
			return newEngine(s, model, "deepseek-flash", approvals, &count)
		}
		b, err := feishu.NewAgentOpsBot(ctx, "token", "", time.Hour, factory, send, dirs, approvals)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { cancel(); b.Wait() }()
		for _, chat := range []string{"a", "b"} {
			post(t, b, chat, "user", chat)
		}
		a := requestID(next(t, out["a"], "edit_file "))
		other := requestID(next(t, out["b"], "edit_file "))
		post(t, b, "a", "user", "next")
		post(t, b, "b", "owner", "approve "+a)
		post(t, b, "a", "stranger", "approve "+a)
		post(t, b, "b", "owner", "approve "+other)
		synctest.Wait()
		checkFile(t, dirs["a"], before)
		checkFile(t, dirs["b"], after)
		if len(out["a"]) != 0 || len(sessions["a"].GetWorkingMemory(20)) != 1 {
			t.Fatal("queue bypassed")
		}
		next(t, out["b"], "文件已改")
		post(t, b, "a", "owner", "reject "+a)
		post(t, b, "a", "owner", "approve "+a)
		b.Wait()
		next(t, out["a"], "文件未改")
		next(t, out["a"], "queued")
		checkFile(t, dirs["a"], before)
		for chat, s := range sessions {
			totals := s.UsageSnapshot()
			if chat == "a" && (totals.PromptTokens != 30 || totals.CompletionTokens != 6 || len(s.GetWorkingMemory(20)) != 6) || chat == "b" && (totals.PromptTokens != 40 || totals.CompletionTokens != 6 || len(s.GetWorkingMemory(20)) != 4) {
				t.Fatal(chat, totals)
			}
			for _, msg := range s.GetWorkingMemory(20) {
				if strings.Contains(msg.Content, "approve ") {
					t.Fatal("control in history")
				}
			}
		}
		checkTraces(t, dirs["a"], "a", 2, "edit_file:intercepted")
		checkTraces(t, dirs["b"], "b", 1, "edit_file:ok")
	})
}

func TestEffectOutcomes(t *testing.T) {
	for _, mode := range []string{"ambiguous", "reload", "cancel", "notification failure"} {
		t.Run(mode, func(t *testing.T) {
			dir := fixture(t)
			if mode == "ambiguous" {
				if err := os.WriteFile(filepath.Join(dir, "nginx.conf"), []byte(before+before), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			approvals := feishu.NewApprovalManager("owner", time.Minute)
			out := make(chan string, 16)
			send := func(_ context.Context, chat, text string) error {
				if mode == "notification failure" && strings.HasPrefix(text, "simulate_reload 模拟") {
					if !approvals.Resolve(requestID(text), chat, "owner", true) {
						t.Error("missing registration")
					}
					return context.Canceled
				}
				out <- text
				return nil
			}
			var reloads atomic.Int64
			var calls int
			model := modelFunc(func(_ context.Context, h []schema.Message) *schema.Message {
				calls++
				if calls == 1 {
					if mode == "ambiguous" {
						return propose("item", "edit_file", editArgs)
					}
					return propose("item", "simulate_reload", "{}")
				}
				last := h[len(h)-1]
				if last.ToolCallID != "item" || mode == "notification failure" && !strings.Contains(last.Content, "notification failed") {
					t.Error(last)
				}
				return message("文件已修好，服务已恢复")
			})
			factory := func(s *session.Session) *engine.AgentEngine {
				return newEngine(s, model, "deepseek-flash", approvals, &reloads)
			}
			b, err := feishu.NewAgentOpsBot(ctx, "token", "", time.Hour, factory, send, map[string]string{"a": dir}, approvals)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { cancel(); b.Wait() }()
			post(t, b, "a", "user", "start")
			if mode != "notification failure" {
				prefix := "simulate_reload 模拟"
				if mode == "ambiguous" {
					prefix = "edit_file nginx.conf"
				}
				id := requestID(next(t, out, prefix))
				if mode == "cancel" {
					post(t, b, "a", "user", "queued")
					cancel()
					b.Wait()
					if approvals.Resolve(id, "a", "owner", true) || calls != 1 || reloads.Load() != 0 {
						t.Fatal("work survived shutdown")
					}
					return
				}
				post(t, b, "a", "owner", "approve "+id)
				post(t, b, "a", "owner", "approve "+id)
			}
			want := map[string]string{"ambiguous": "文件未改", "reload": "已模拟重载", "notification failure": "未执行重载"}[mode]
			next(t, out, want+"、服务未验证")
			b.Wait()
			if calls != 2 || reloads.Load() != map[string]int64{"reload": 1}[mode] {
				t.Fatal(calls, reloads.Load())
			}
			if mode == "ambiguous" {
				checkFile(t, dir, before+before)
			} else {
				checkFile(t, dir, before)
			}
		})
	}
}
