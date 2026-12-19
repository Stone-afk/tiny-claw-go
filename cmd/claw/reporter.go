package main

import (
	"context"
	"fmt"
	"io"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/observability"
)

type terminalReporter struct {
	out, diagnostics io.Writer
	err              error
}

func (r *terminalReporter) Err() error { return r.err }

func (r *terminalReporter) OnThinking(context.Context) { fmt.Fprintln(r.diagnostics, "正在规划") }
func (r *terminalReporter) OnToolCall(_ context.Context, name, args string) {
	fmt.Fprintf(r.diagnostics, "开始 %q\n", name)
}
func (r *terminalReporter) OnToolResult(_ context.Context, name, result string, failed bool) {
	fmt.Fprintf(r.diagnostics, "结束 %q failed=%t\n", name, failed)
}
func (r *terminalReporter) OnMessage(_ context.Context, text string) {
	if r.err == nil {
		var n int
		n, r.err = fmt.Fprintln(r.out, text)
		if r.err == nil && n != len(text)+1 {
			r.err = io.ErrShortWrite
		}
	}
}

func reportTotals(dst io.Writer, s *session.Session, tracker *observability.CostTracker) {
	total := s.UsageSnapshot()
	amount := fmt.Sprintf("%.7f", total.CNY)
	if total.Unpriced {
		amount = "缺报价，已报价部分 " + amount
	}
	if tracker.MissingUsage() {
		amount += "，缺用量"
	}
	fmt.Fprintf(dst, "本进程会话合计 input=%d output=%d CNY=%s（仅含成功且已报告用量的教学估算）\n", total.PromptTokens, total.CompletionTokens, amount)
}
