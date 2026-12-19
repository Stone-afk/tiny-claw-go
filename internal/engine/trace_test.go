package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type traceReader func(context.Context, json.RawMessage) (string, error)

func (traceReader) Name() string                      { return "read_file" }
func (traceReader) Definition() schema.ToolDefinition { return schema.ToolDefinition{} }
func (f traceReader) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return f(ctx, args)
}

func readRun(t *testing.T, dir string) *observability.Span {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".claw/traces/*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v: %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || bytes.Contains(data, []byte("PRIVATE")) {
		t.Fatal("read failed or leaked content", err)
	}
	root := new(observability.Span)
	if err := json.Unmarshal(data, root); err != nil {
		t.Fatal(err)
	}
	if root.Name != "Agent.Run" {
		t.Fatal(root.Name)
	}
	var check func(*observability.Span)
	check = func(s *observability.Span) {
		if s.StartTime.IsZero() || s.EndTime.Before(s.StartTime) || s.DurationMs < 0 || s.DurationMs > s.EndTime.Sub(s.StartTime).Milliseconds()+1 || s.DurationMs < s.EndTime.Sub(s.StartTime).Milliseconds()-1 || s.Attributes["status"] == nil {
			t.Fatalf("invalid span %s", s.Name)
		}
		t.Log(s.Name, s.StartTime.Sub(root.StartTime), s.EndTime.Sub(root.StartTime), s.Attributes)
		for _, child := range s.Children {
			if child.StartTime.Before(s.StartTime) || child.EndTime.After(s.EndTime) {
				t.Fatal("outside parent", child.Name)
			}
			check(child)
		}
	}
	check(root)
	return root
}

func findSpan(t *testing.T, p *observability.Span, name, id, status string) *observability.Span {
	t.Helper()
	wantTag := fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
	for _, s := range p.Children {
		if s.Name == name && (id == "" || s.Attributes["call_id"] == wantTag) {
			if s.Attributes["status"] != status {
				t.Fatal(name, s.Attributes)
			}
			return s
		}
	}
	t.Fatalf("missing %s %s", name, id)
	return nil
}

type reverseReads struct {
	tools.Registry
	finishedB chan struct{}
}

func (r reverseReads) Execute(ctx context.Context, c schema.ToolCall) schema.ToolResult {
	result := r.Registry.Execute(ctx, c)
	if c.ID == "B" {
		close(r.finishedB)
	}
	return result
}

func traceReads() *schema.Message {
	return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{
		{ID: "A", Name: "read_file", Arguments: json.RawMessage(`{"path":"PRIVATE-a"}`)},
		{ID: "B", Name: "read_file", Arguments: json.RawMessage(`{"path":"PRIVATE-b"}`)},
	}}
}

func TestTraceParallelTurns(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := fresh(t.TempDir())
	r := reverseReads{tools.NewRegistry(), make(chan struct{})}
	startedA := make(chan struct{})
	r.Register(traceReader(func(ctx context.Context, args json.RawMessage) (string, error) {
		gate := startedA
		if strings.Contains(string(args), "PRIVATE-a") {
			close(startedA)
			gate = r.finishedB
		}
		select {
		case <-gate:
			return "PRIVATE-result", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}))
	var counts []int
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		counts = append(counts, len(h))
		if len(counts) == 1 {
			return traceReads(), nil
		}
		if h[len(h)-2].ToolCallID != "A" || h[len(h)-1].ToolCallID != "B" {
			t.Fatal("reordered results")
		}
		return &schema.Message{Role: schema.RoleAssistant, Content: "PRIVATE-answer"}, nil
	})
	if err := NewAgentEngine(model, r, s.WorkDir, false, false).Handle(ctx, s, "PRIVATE-input", nil); err != nil {
		t.Fatal(err)
	}
	root := readRun(t, s.WorkDir)
	one := findSpan(t, root, "Turn-1", "", "ok")
	two := findSpan(t, root, "Turn-2", "", "ok")
	if root.Attributes["status"] != "ok" || len(root.Children) != 2 || len(one.Children) != 3 || len(two.Children) != 1 || one.EndTime.After(two.StartTime) || len(counts) != 2 {
		t.Fatal("unexpected turns")
	}
	for i, turn := range []*observability.Span{one, two} {
		action := findSpan(t, turn, "LLM.Action", "", "ok")
		if action.Attributes["context_message_count"] != float64(counts[i]) || turn.Attributes["context_message_count"] != float64(counts[i]) || len(action.Children) != 0 {
			t.Fatal("wrong model span")
		}
	}
	a := findSpan(t, one, "Tool.Execute", "A", "ok")
	b := findSpan(t, one, "Tool.Execute", "B", "ok")
	if !a.StartTime.Before(b.EndTime) || !b.StartTime.Before(a.EndTime) || a.EndTime.Before(b.EndTime) || len(a.Children)+len(b.Children) != 0 {
		t.Fatal("expected overlapping reads with B finishing first")
	}
}

func TestTraceDeniedThenModelFailure(t *testing.T) {
	s := fresh(t.TempDir())
	r := tools.NewRegistry()
	r.Register(traceReader(func(context.Context, json.RawMessage) (string, error) {
		t.Error("denied tool executed")
		return "", nil
	}))
	r.Use(func(context.Context, schema.ToolCall) (bool, string) { return false, "permission denied PRIVATE" })
	failure := errors.New("PRIVATE")
	n := 0
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		n++
		if n == 1 {
			reply := traceReads()
			reply.ToolCalls[1].ID = "PRIVATE-b"
			return reply, nil
		}
		if h[len(h)-1].ToolCallID != "PRIVATE-b" || !strings.Contains(h[len(h)-1].Content, "permission denied PRIVATE\n\n[系统救援指南]") {
			t.Fatal("lost call ID, denial or recovery")
		}
		return nil, failure
	})
	if err := NewAgentEngine(model, r, s.WorkDir, false, false).Handle(t.Context(), s, "PRIVATE", nil); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	root := readRun(t, s.WorkDir)
	if root.Attributes["status"] != "error" || n != 2 {
		t.Fatal(root.Attributes, n)
	}
	one := findSpan(t, root, "Turn-1", "", "ok")
	for _, id := range []string{"A", "PRIVATE-b"} {
		findSpan(t, one, "Tool.Execute", id, "intercepted")
	}
	findSpan(t, findSpan(t, root, "Turn-2", "", "error"), "LLM.Action", "", "error")
}

func TestTraceCancelledReads(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := fresh(t.TempDir())
	r := tools.NewRegistry()
	var entered atomic.Int32
	r.Register(traceReader(func(ctx context.Context, _ json.RawMessage) (string, error) {
		if entered.Add(1) == 2 {
			cancel()
		}
		<-ctx.Done()
		return "", ctx.Err()
	}))
	model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) { return traceReads(), nil })
	if err := NewAgentEngine(model, r, s.WorkDir, false, false).Handle(ctx, s, "PRIVATE", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	root := readRun(t, s.WorkDir)
	if root.Attributes["status"] != "cancelled" || len(root.Children) != 1 {
		t.Fatal(root.Attributes)
	}
	one := findSpan(t, root, "Turn-1", "", "cancelled")
	for _, id := range []string{"A", "B"} {
		findSpan(t, one, "Tool.Execute", id, "cancelled")
	}
}

func TestTraceThinking(t *testing.T) {
	s := fresh(t.TempDir())
	s.Append(schema.Message{Role: schema.RoleAssistant, Content: strings.Repeat("PRIVATE", 600)})
	for range 6 {
		s.Append(schema.Message{Role: schema.RoleUser, Content: "old"})
	}
	var counts []int
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		if !strings.Contains(h[1].Content, "折叠") {
			t.Fatal("expected compacted history")
		}
		counts = append(counts, len(h))
		return &schema.Message{Role: schema.RoleAssistant, Content: "PRIVATE", Usage: schema.NewUsage(2, 1)}, nil
	})
	tracker := observability.NewCostTracker(model, "deepseek-flash", s)
	if err := NewAgentEngine(tracker, tools.NewRegistry(), s.WorkDir, true, false).Handle(t.Context(), s, "question", nil); err != nil {
		t.Fatal(err)
	}
	turn := findSpan(t, readRun(t, s.WorkDir), "Turn-1", "", "ok")
	if len(counts) != 2 || s.UsageSnapshot().PromptTokens != 4 || turn.Attributes["context_message_count"] != float64(counts[1]) {
		t.Fatal(counts, turn.Attributes)
	}
	for i, name := range []string{"LLM.Thinking", "LLM.Action"} {
		if findSpan(t, turn, name, "", "ok").Attributes["context_message_count"] != float64(counts[i]) {
			t.Fatal(name)
		}
	}
}

func TestTraceSessions(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for _, id := range []string{"../PRIVATE", "PRIVATE/b"} {
		wg.Go(func() {
			s := fresh(dir)
			s.ID = id
			model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
				return &schema.Message{Role: schema.RoleAssistant}, nil
			})
			if err := NewAgentEngine(model, tools.NewRegistry(), dir, id == "../PRIVATE", false).Handle(t.Context(), s, "PRIVATE", nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for id, n := range map[string]int{"../PRIVATE": 2, "PRIVATE/b": 1} {
		tag := fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
		files, err := filepath.Glob(filepath.Join(dir, ".claw/traces/trace_"+tag+"_*.json"))
		if err != nil || len(files) != 1 {
			t.Fatal(files, err)
		}
		data, err := os.ReadFile(files[0])
		var root observability.Span
		if err != nil || json.Unmarshal(data, &root) != nil || bytes.Contains(data, []byte("PRIVATE")) || root.Attributes["session_tag"] != tag || len(root.Children) != 1 || len(root.Children[0].Children) != n {
			t.Fatal("session mismatch", err)
		}
	}
}

func TestTraceExportFailure(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("PRIVATE", nil, 0600); err != nil {
		t.Fatal(err)
	}
	logFile, err := os.CreateTemp(dir, "log")
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	old := os.Stderr
	os.Stderr = logFile
	defer func() { os.Stderr = old }()
	failure := errors.New("PRIVATE")
	for _, work := range []string{"", "PRIVATE"} {
		model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) { return nil, failure })
		if err := NewAgentEngine(model, tools.NewRegistry(), work, false, false).Handle(t.Context(), fresh(work), "PRIVATE", nil); !errors.Is(err, failure) {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(".claw"); !os.IsNotExist(err) {
		t.Fatal("unexpected fallback", err)
	}
	data, err := os.ReadFile(logFile.Name())
	if err != nil || bytes.Contains(data, []byte("PRIVATE")) || bytes.Count(data, []byte("trace export failed")) != 2 {
		t.Fatal("missing or unsafe diagnostic", err)
	}
}

func TestTraceBeforeGenerate(t *testing.T) {
	for _, cancelled := range []bool{true, false} {
		s := fresh(t.TempDir())
		model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
			t.Fatal("unexpected model call")
			return nil, nil
		})
		e := NewAgentEngine(model, tools.NewRegistry(), s.WorkDir, false, false)
		e.MaxRequestBytes = 1
		s.Append(schema.Message{Role: schema.RoleUser, Content: "PRIVATE"})
		ctx, cancel := context.WithCancel(t.Context())
		if cancelled {
			cancel()
		}
		err := e.Run(ctx, s, nil)
		cancel()
		root := readRun(t, s.WorkDir)
		if cancelled {
			if !errors.Is(err, context.Canceled) || len(root.Children) != 0 || root.Attributes["status"] != "cancelled" {
				t.Fatal(err, root.Attributes)
			}
		} else {
			turn := findSpan(t, root, "Turn-1", "", "error")
			if err == nil || len(turn.Children) != 0 || root.Attributes["status"] != "error" {
				t.Fatal(err, root.Attributes)
			}
		}
	}
}
