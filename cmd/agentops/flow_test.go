package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/feishu"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/schema"
)

const before = "locat / {\n"
const after = "location / {\n"
const summary = "文件已改、重载被拒、服务未验证"
const editArgs = `{"path":"nginx.conf","old_text":"locat / {","new_text":"location / {"}`

func fixture(t *testing.T) string {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"nginx.conf":                             before,
		"error.log":                              `unknown directive "locat"`,
		"AGENTS.md":                              "先读 error.log 再查 nginx.conf，按工具结果报告，服务未验证。",
		".claw/skills/ops_troubleshoot/SKILL.md": "---\nname: ops_troubleshoot\ndescription: 排查 502\n---\n先读 error.log 再查 nginx.conf。",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func checkFile(t *testing.T, dir, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "nginx.conf"))
	if err != nil || string(data) != want {
		t.Fatalf("config=%q err=%v", data, err)
	}
}

type modelFunc func(context.Context, []schema.Message) *schema.Message

func (f modelFunc) Generate(ctx context.Context, h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
	return f(ctx, h), nil
}

func message(text string) *schema.Message {
	return &schema.Message{Role: schema.RoleAssistant, Content: text, Usage: schema.NewUsage(10, 2)}
}

func propose(id, name, args string) *schema.Message {
	m := message("")
	m.ToolCalls = []schema.ToolCall{{ID: id, Name: name, Arguments: json.RawMessage(args)}}
	return m
}

func post(t *testing.T, b *feishu.Bot, chat, user, text string) {
	t.Helper()
	nested, _ := json.Marshal(map[string]string{"text": text})
	body := fmt.Sprintf(`{"schema":"2.0","header":{"token":"token","event_type":"im.message.receive_v1"},"event":{"sender":{"sender_type":"user","sender_id":{"open_id":%q}},"message":{"chat_id":%q,"message_type":"text","content":%q}}}`, user, chat, nested)
	w := httptest.NewRecorder()
	b.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/event", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
}

func next(t *testing.T, out <-chan string, prefix string) string {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case line := <-out:
			t.Log(line)
			if strings.HasPrefix(line, prefix) {
				return line
			}
		case <-timer.C:
			t.Fatal("missing " + prefix)
		}
	}
}

func TestAgentOpsApprovalFlow(t *testing.T) {
	dir := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	gate := make(chan struct{})
	var calls int
	model := modelFunc(func(ctx context.Context, h []schema.Message) *schema.Message {
		calls++
		last := h[len(h)-1]
		switch calls {
		case 1:
			select {
			case <-gate:
			case <-ctx.Done():
				return nil
			}
			if last.Content == "分析样例 502" {
				return propose("log", "read_file", `{"path":"error.log"}`)
			}
		case 2:
			if last.ToolCallID == "log" && strings.Contains(last.Content, "unknown directive") {
				return propose("conf", "read_file", `{"path":"nginx.conf"}`)
			}
		case 3:
			if last.ToolCallID == "conf" && strings.Contains(last.Content, "locat / {") {
				return propose("A", "edit_file", editArgs)
			}
		case 4:
			if last.ToolCallID == "A" && last.Content == "nginx.conf" {
				return propose("B", "simulate_reload", "{}")
			}
		case 5:
			if last.ToolCallID == "B" && strings.Contains(last.Content, "approval rejected") {
				return message(summary)
			}
		}
		t.Errorf("unexpected observation %d %+v", calls, last)
		return message("unexpected")
	})
	out := make(chan string, 32)
	send := sdkSender("fake-flow", "private", fakeHTTP{t, func(text string) (string, error) {
		out <- text
		return delivered, nil
	}})
	approvals := feishu.NewApprovalManager("owner", time.Minute)
	var reloads atomic.Int64
	var bound *session.Session
	factory := func(s *session.Session) *engine.AgentEngine {
		bound = s
		return newEngine(s, model, "deepseek-flash", approvals, &reloads)
	}
	b, err := feishu.NewAgentOpsBot(ctx, "token", "", time.Minute, factory, send, map[string]string{"a": dir}, approvals)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); b.Wait() }()
	post(t, b, "a", "user", "分析样例 502")
	close(gate)
	a := next(t, out, "edit_file nginx.conf")
	if !strings.Contains(a, `"locat / {" → "location / {" approve `) {
		t.Fatal(a)
	}
	checkFile(t, dir, before)
	post(t, b, "a", "owner", "approve "+requestID(a))
	r := next(t, out, "simulate_reload ")
	if !strings.Contains(r, "模拟重载") || requestID(a) == requestID(r) {
		t.Fatal("reused approval")
	}
	checkFile(t, dir, after)
	post(t, b, "a", "owner", "reject "+requestID(r))
	next(t, out, summary)
	b.Wait()
	totals := bound.UsageSnapshot()
	if calls != 5 || totals.PromptTokens != 50 || totals.CompletionTokens != 10 || math.Abs(totals.CNY-0.000009) > 1e-12 || totals.Unpriced || reloads.Load() != 0 {
		t.Fatal(calls, totals, reloads.Load())
	}
	t.Logf("usage=%+v reloads=%d", totals, reloads.Load())
	checkFile(t, dir, after)
	checkTraces(t, dir, "a", 1, "read_file:ok read_file:ok edit_file:ok simulate_reload:intercepted")
}

func requestID(line string) string { return strings.Fields(line)[len(strings.Fields(line))-1] }

func checkTraces(t *testing.T, dir, chat string, n int, want string) {
	files, err := filepath.Glob(filepath.Join(dir, ".claw/traces/trace_*.json"))
	if err != nil || len(files) != n {
		t.Fatal(files, err)
	}
	var results []string
	var walk func(*observability.Span)
	walk = func(s *observability.Span) {
		if s.EndTime.IsZero() || s.Attributes["status"] == nil {
			t.Fatal(s.Name)
		}
		if s.Name == "Tool.Execute" {
			results = append(results, fmt.Sprint(s.Attributes["tool_name"], ":", s.Attributes["status"]))
		}
		for _, child := range s.Children {
			walk(child)
		}
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		var root observability.Span
		if err != nil || json.Unmarshal(data, &root) != nil || root.Attributes["session_tag"] != observability.IDTag(chat) || root.Attributes["status"] != "ok" {
			t.Fatal("bad trace", err)
		}
		walk(&root)
	}
	t.Log(results)
	if strings.Join(results, " ") != want {
		t.Fatal(results)
	}
}
