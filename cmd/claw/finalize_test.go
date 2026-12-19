package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func runAnswer(t *testing.T, dir string, out io.Writer, onRequest func()) error {
	t.Helper()
	model := delegationScript(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
		onRequest()
		return &schema.Message{Role: schema.RoleAssistant, Content: "answer", Usage: schema.NewUsage(100, 20)}, nil
	})
	return run([]string{"-dir", dir, "-prompt", "task"}, dependencies{
		ctx: t.Context(), out: out, diagnostics: io.Discard,
		model: func() (string, func() provider.LLMProvider, error) {
			return "deepseek-flash", func() provider.LLMProvider { return model }, nil
		},
		command: func(dir string) (tools.BaseTool, error) { return tools.NewBashTool(dir) },
	})
}

func TestCLIUnwritableWorkspace(t *testing.T) {
	for _, name := range []string{"root", "existing traces", "read-only traces", "external link"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, ".claw", "traces")
			if name == "external link" {
				outside := t.TempDir()
				if err := os.Symlink(outside, filepath.Join(dir, ".claw")); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
						t.Fatal(entries, err)
					}
				}()
			} else {
				if name != "root" {
					if err := os.MkdirAll(target, 0700); err != nil {
						t.Fatal(err)
					}
				}
				if name != "read-only traces" {
					target = dir
				}
				if err := os.Chmod(target, 0500); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(target, 0700)
			}
			var out bytes.Buffer
			calls := 0
			err := runAnswer(t, dir, &out, func() { calls++ })
			if err == nil || calls != 0 || out.Len() != 0 || len(traces(t, dir)) != 0 {
				t.Fatalf("err=%v calls=%d stdout=%q", err, calls, out.String())
			}
		})
	}
}

func TestCLIAnswerFailure(t *testing.T) {
	dir := t.TempDir()
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	err := runAnswer(t, dir, writer, func() {})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	files := traces(t, dir)
	if len(files) != 1 {
		t.Fatal(files)
	}
	for path := range files {
		var root observability.Span
		raw, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(raw, &root) != nil {
			t.Fatal("invalid trace", err)
		}
		checkSpan(t, &root, "Agent.Run", "error")
		checkSpan(t, root.Children[0], "Turn-1", "error")
		checkSpan(t, root.Children[0].Children[0], "LLM.Action", "ok")
	}
}

func TestCLITraceExportFailure(t *testing.T) {
	dir := t.TempDir()
	err := runAnswer(t, dir, io.Discard, func() {
		// Make the trace destination unavailable after preflight.
		if err := os.MkdirAll(filepath.Join(dir, ".claw"), 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, ".claw", "traces")
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		put(t, dir, ".claw/traces", "occupied")
	})
	if err == nil || !strings.Contains(err.Error(), "trace export failed") || strings.Contains(err.Error(), dir) {
		t.Fatal(err)
	}
}
