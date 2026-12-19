// Package eval scores workspaces produced by the ordinary agent loop.
package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// Setup and Validate are trusted, context-aware callbacks. Validation errors
// must be public assertion summaries, never raw command or model output.
type TestCase struct {
	ID, Name, TaskPrompt string
	Setup, Validate      func(context.Context, string) error
	Writable             string // exact relative file name, empty for read-only
	MaxTurns             int
	Timeout              time.Duration
}

type TestResult struct {
	ID, Stage, Error, WorkDir, Trace string
	Passed, MissingUsage, Unpriced   bool
	DurationMs                       int64
	TotalCostCNY                     float64
	ExitCode                         *int
}

type BenchmarkRunner struct {
	Factory           func(TestCase) (provider.LLMProvider, error)
	Model, Mode, Root string
	Output            io.Writer
}

func (r BenchmarkRunner) RunSuite(ctx context.Context, cases []TestCase) []TestResult {
	results := make([]TestResult, 0, len(cases))
	out := r.Output
	if out == nil {
		out = io.Discard
	}
	passed := 0
	total := 0.0
	incomplete := false
	for _, tc := range cases {
		v := r.run(ctx, tc)
		results = append(results, v)
		total += v.TotalCostCNY
		if v.Passed {
			passed++
		}
		trace := v.Trace
		if trace == "" {
			trace = "unavailable"
		}
		fmt.Fprintf(out, "%s passed=%t duration_ms=%d CNY=%.9f trace=%s", v.ID, v.Passed, v.DurationMs, v.TotalCostCNY, trace)
		if !v.Passed {
			fmt.Fprintf(out, " stage=%s error=%s", v.Stage, v.Error)
		}
		if v.ExitCode != nil {
			fmt.Fprintf(out, " exit=%d", *v.ExitCode)
		}
		if v.MissingUsage {
			fmt.Fprint(out, " missing_usage")
		}
		if v.Unpriced {
			fmt.Fprint(out, " unpriced")
		}
		incomplete = incomplete || v.MissingUsage || v.Unpriced
		fmt.Fprintln(out)
	}
	rate := "N/A"
	if len(results) > 0 {
		rate = fmt.Sprintf("%.2f%%", 100*float64(passed)/float64(len(results)))
		rate = strings.Replace(rate, ".00%", "%", 1)
	}
	fmt.Fprintf(out, "mode=%s total=%d passed=%d rate=%s CNY=%.9f incomplete=%t\n", r.Mode, len(results), passed, rate, total, incomplete)
	return results
}

func (r BenchmarkRunner) run(parent context.Context, tc TestCase) (v TestResult) {
	start := time.Now()
	if tc.Timeout <= 0 {
		tc.Timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, tc.Timeout)
	defer cancel()
	v.ID = tc.ID
	v.Stage = "setup"
	defer func() {
		v.DurationMs = time.Since(start).Milliseconds()
		if ctx.Err() != nil {
			v.Error = ctx.Err().Error()
		}
		v.Passed = v.Error == ""
		if v.Passed {
			v.Stage = ""
		}
	}()
	if ctx.Err() != nil {
		return
	}
	if tc.Validate == nil {
		v.Error = "missing validator"
		return
	}
	dir, err := os.MkdirTemp(r.Root, "bench-")
	if err != nil {
		v.Error = "cannot create workspace"
		return
	}
	v.WorkDir = dir
	if tc.Setup != nil && tc.Setup(ctx, dir) != nil {
		v.Error = "fixture setup failed"
		return
	}
	if ctx.Err() != nil {
		return
	}
	v.Stage = "factory"
	if r.Factory == nil {
		v.Error = "missing provider factory"
		return
	}
	p, err := r.Factory(tc)
	if err != nil || p == nil {
		v.Error = "provider unavailable"
		return
	}
	if ctx.Err() != nil {
		return
	}
	v.Stage = "tools"
	registry := tools.NewRegistry()
	read, err := tools.NewReadFileTool(dir)
	if err != nil {
		v.Error = "cannot open reader"
		return
	}
	defer read.Close()
	edit, err := tools.NewEditFileTool(dir)
	if err != nil {
		v.Error = "cannot open editor"
		return
	}
	defer edit.Close()
	write, err := tools.NewWriteFileTool(dir)
	if err != nil {
		v.Error = "cannot open writer"
		return
	}
	defer write.Close()
	registry.Register(read)
	registry.Register(edit)
	registry.Register(write)
	registry.Use(func(_ context.Context, c schema.ToolCall) (bool, string) {
		var fields map[string]json.RawMessage
		var path string
		if json.Unmarshal(c.Arguments, &fields) != nil || json.Unmarshal(fields["path"], &path) != nil || !filepath.IsLocal(path) || filepath.Clean(path) != path || strings.HasPrefix(strings.ToLower(path), ".claw") {
			return false, "invalid path"
		}
		return c.Name == "read_file" || path == tc.Writable, "only the requested file is writable"
	})
	if ctx.Err() != nil {
		return
	}
	v.Stage = "engine"
	s := new(session.SessionManager).GetOrCreate(filepath.Base(dir), dir)
	tracker := observability.NewCostTracker(p, r.Model, s)
	var failed atomic.Bool
	tracker.Report = func(c observability.Call) {
		if c.Status == observability.Failed {
			failed.Store(true)
		}
	}
	agent := engine.NewAgentEngine(tracker, registry, dir, false, false)
	agent.MaxTurns = tc.MaxTurns
	err = agent.Handle(ctx, s, tc.TaskPrompt, nil)
	totals := s.UsageSnapshot()
	v.TotalCostCNY, v.Unpriced = totals.CNY, totals.Unpriced
	v.MissingUsage = failed.Load() || tracker.MissingUsage()
	traceDir := filepath.Join(dir, ".claw", "traces")
	entries, _ := os.ReadDir(traceDir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "trace_"+observability.IDTag(s.ID)+"_") && strings.HasSuffix(entry.Name(), ".json") {
			v.Trace = filepath.Join(traceDir, entry.Name())
			break
		}
	}
	if err != nil {
		v.Error = "agent execution failed"
		if errors.Is(err, engine.ErrTurnLimit) {
			v.Error = engine.ErrTurnLimit.Error()
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	v.Stage = "validate"
	if err := tc.Validate(ctx, dir); err != nil {
		v.Error = strings.Trim(fmt.Sprintf("%.240q", err.Error()), "\"")
		if v.Error == "" {
			v.Error = "validation failed"
		}
		var failure *commandFailure
		if errors.As(err, &failure) {
			v.ExitCode = &failure.code
		}
	}
	return
}
