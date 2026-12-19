package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type dependencies struct {
	ctx              context.Context
	out, diagnostics io.Writer
	model            func() (string, func() provider.LLMProvider, error)
	command          func(string) (tools.BaseTool, error)
}

func main() {
	// Let the reporter receive EPIPE and finish the trace when stdout closes.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(os.Args[1:], dependencies{
		ctx: ctx, out: os.Stdout, diagnostics: os.Stderr,
		model:   provider.FromEnv,
		command: func(dir string) (tools.BaseTool, error) { return tools.NewBashTool(dir) },
	})
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, d dependencies) (err error) {
	flags := flag.NewFlagSet("claw", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	prompt := flags.String("prompt", "", "task text")
	workspace := flags.String("dir", ".", "workspace")
	id := flags.String("session", "cli_default_session", "session name")
	if flags.Parse(args) != nil || flags.NArg() != 0 || strings.TrimSpace(*prompt) == "" || *workspace == "" || strings.TrimSpace(*id) == "" {
		return errors.New("usage: claw -prompt <task> [-dir <workspace>] [-session <name>]")
	}
	dir, err := filepath.Abs(*workspace)
	if err != nil {
		return errors.New("cannot resolve workspace")
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return errors.New("cannot resolve workspace")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return errors.New("invalid workspace directory")
	}
	name, newModel, err := d.model()
	if err != nil {
		return err
	}
	if err := observability.CheckWorkspace(dir); err != nil {
		return err
	}
	var sessions session.SessionManager
	s := sessions.GetOrCreate(*id, dir)
	tracker := observability.NewCostTracker(newModel(), name, s)
	tracker.Report = func(call observability.Call) { fmt.Fprintln(d.diagnostics, call) }
	registry := tools.NewRegistry()
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	writer, err := tools.NewWriteFileTool(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, writer.Close()) }()
	editor, err := tools.NewEditFileTool(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, editor.Close()) }()
	bash, err := d.command(dir)
	if err != nil {
		return err
	}
	for _, tool := range []tools.BaseTool{reader, writer, editor, bash} {
		registry.Register(tool)
	}
	agent := engine.NewAgentEngine(tracker, registry, dir, false, true)
	agent.RequireTrace = true
	reporter := &terminalReporter{out: d.out, diagnostics: d.diagnostics}
	err = agent.Handle(d.ctx, s, *prompt, reporter)
	reportTotals(d.diagnostics, s, tracker)
	return err
}
