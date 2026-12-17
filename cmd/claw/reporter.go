package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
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

func runTerminal(ctx context.Context, agent *engine.AgentEngine, prompt string) error {
	r := &terminalReporter{}
	var sessions session.SessionManager
	err := agent.Handle(ctx, sessions.GetOrCreate("terminal", agent.DefaultDir()), prompt, r)
	return errors.Join(err, r.err)
}
