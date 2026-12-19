package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/observability"
)

type terminalReporter struct{ err error }

func (*terminalReporter) OnThinking(context.Context) { log.Print("正在规划") }
func (*terminalReporter) OnToolCall(_ context.Context, name, args string) {
	log.Printf("开始 %q", name)
}
func (*terminalReporter) OnToolResult(_ context.Context, name, result string, failed bool) {
	log.Printf("结束 %q failed=%t", name, failed)
}
func (r *terminalReporter) OnMessage(_ context.Context, text string) {
	if r.err == nil {
		_, r.err = fmt.Fprintln(os.Stdout, text)
	}
}

func terminalSession(dir string) *session.Session {
	var sessions session.SessionManager
	return sessions.GetOrCreate("terminal", dir)
}

func reportTotals(s *session.Session, tracker *observability.CostTracker) {
	total := s.UsageSnapshot()
	amount := fmt.Sprintf("%.7f", total.CNY)
	if total.Unpriced {
		amount = "缺报价，已报价部分 " + amount
	}
	if tracker.MissingUsage() {
		amount += "，缺用量"
	}
	log.Printf("会话合计 input=%d output=%d CNY=%s（仅含成功且已报告用量的教学估算）", total.PromptTokens, total.CompletionTokens, amount)
}

func runTerminal(ctx context.Context, s *session.Session, agent *engine.AgentEngine, prompt string) error {
	r := &terminalReporter{}
	err := agent.Handle(ctx, s, prompt, r)
	return errors.Join(err, r.err)
}
