package observability_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type script func(context.Context, []schema.Message, []schema.ToolDefinition) (*schema.Message, error)

func (f script) Generate(ctx context.Context, h []schema.Message, d []schema.ToolDefinition) (*schema.Message, error) {
	return f(ctx, h, d)
}

type clockTool struct{ started, release chan struct{} }

func (clockTool) Name() string                      { return "date" }
func (clockTool) Definition() schema.ToolDefinition { return schema.ToolDefinition{} }
func (c clockTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	if string(args) != "{}" {
		return "", errors.New("changed arguments")
	}
	close(c.started)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-c.release:
		return "12:00", nil
	}
}

func TestCostTrackerTimeQuery(t *testing.T) {
	type key struct{}
	ctx, cancel := context.WithTimeout(context.WithValue(t.Context(), key{}, "value"), 5*time.Second)
	defer cancel()
	s := &session.Session{WorkDir: t.TempDir()}
	clock := clockTool{make(chan struct{}), make(chan struct{})}
	r := tools.NewRegistry()
	r.Register(clock)
	n := 0
	model := script(func(got context.Context, h []schema.Message, d []schema.ToolDefinition) (*schema.Message, error) {
		n++
		deadline, ok := got.Deadline()
		want, _ := ctx.Deadline()
		if !ok || !deadline.Equal(want) || got.Done() != ctx.Done() || got.Value(key{}) != "value" || len(d) != 1 || d[0].Name != "date" {
			return nil, errors.New("lost context or tools")
		}
		last := h[len(h)-1]
		if n == 1 && last.Content == "time?" {
			return &schema.Message{Role: schema.RoleAssistant, Usage: schema.NewUsage(100, 20), ToolCalls: []schema.ToolCall{{ID: "A", Name: "date", Arguments: json.RawMessage("{}")}}}, nil
		}
		if n != 2 || last.ToolCallID != "A" || last.Content != "12:00" {
			return nil, errors.New("unexpected observation")
		}
		return &schema.Message{Role: schema.RoleAssistant, Content: "noon", Usage: schema.NewUsage(180, 10)}, nil
	})
	var calls []observability.Call
	tracker := observability.NewCostTracker(model, "deepseek-flash", s)
	tracker.Report = func(c observability.Call) { calls = append(calls, c) }
	agent := engine.NewAgentEngine(tracker, r, s.WorkDir, false, false)
	done := make(chan error, 1)
	go func() { done <- agent.Handle(ctx, s, "time?", nil) }()
	select {
	case <-clock.started:
		if n != 1 || len(calls) != 1 || s.UsageSnapshot().PromptTokens != 100 {
			t.Error("expected one completed call during tool execution")
		}
		close(clock.release)
	case err := <-done:
		t.Fatal("tool skipped", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(calls) != 2 || s.GetWorkingMemory(1)[0].Content != "noon" {
		t.Fatal(n, calls)
	}
	for i, want := range []struct {
		in, out int64
		cost    float64
	}{{100, 20, 0.000018}, {180, 10, 0.0000285}} {
		c := calls[i]
		if c.Status != observability.Priced || c.Latency < 0 || c.PromptTokens != want.in || c.CompletionTokens != want.out || math.Abs(c.CNY-want.cost) > 1e-12 {
			t.Fatal(c)
		}
		t.Log(c)
	}
	total := s.UsageSnapshot()
	if total.PromptTokens != 280 || total.CompletionTokens != 30 || total.Unpriced || math.Abs(total.CNY-0.0000465) > 1e-12 {
		t.Fatal(total)
	}
	t.Logf("total %+v", total)
}

func TestCostTrackerOutcomes(t *testing.T) {
	s := new(session.Session)
	s.RecordUsage(schema.Usage{PromptTokens: 1}, 1, true)
	reply := &schema.Message{Content: "private", Usage: schema.NewUsage(5, 2)}
	for _, tt := range []struct {
		name   string
		msg    *schema.Message
		err    error
		status string
	}{
		{"empty", nil, nil, observability.Missing},
		{"missing", &schema.Message{}, nil, observability.Missing},
		{"zero", &schema.Message{Usage: &schema.Usage{}}, nil, observability.Missing},
		{"invalid", &schema.Message{Usage: &schema.Usage{PromptTokens: 1, CompletionTokens: -1}}, nil, observability.Missing},
		{"failed", reply, errors.New("private failure"), observability.Failed},
		{"cancelled", nil, context.Canceled, observability.Failed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := s.UsageSnapshot()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.err == context.Canceled {
				cancel()
			}
			tracker := observability.NewCostTracker(script(func(got context.Context, h []schema.Message, d []schema.ToolDefinition) (*schema.Message, error) {
				if got != ctx || h != nil || d != nil {
					t.Fatal("changed arguments")
				}
				return tt.msg, tt.err
			}), "deepseek-flash", s)
			reports := 0
			tracker.Report = func(c observability.Call) {
				reports++
				if c.Status != tt.status || c.Latency < 0 || c.CNY != 0 || strings.Contains(c.String(), "private") {
					t.Fatal(c)
				}
			}
			got, err := tracker.Generate(ctx, nil, nil)
			if got != tt.msg || err != tt.err || reports != 1 || s.UsageSnapshot() != before || tracker.MissingUsage() != (tt.status == observability.Missing) {
				t.Fatal(got, err, reports, s.UsageSnapshot())
			}
		})
	}
	model := script(func(context.Context, []schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
		return reply, nil
	})
	for _, tracker := range []*observability.CostTracker{observability.NewCostTracker(model, "deepseek-flash", nil), observability.NewCostTracker(model, "deepseek-flash-extra", s), observability.NewCostTracker(model, "deepseek-flash", s)} {
		if got, err := tracker.Generate(t.Context(), nil, nil); got != reply || err != nil {
			t.Fatal(got, err)
		}
	}
	if got := s.UsageSnapshot(); !got.Unpriced || got.PromptTokens != 11 || got.CompletionTokens != 4 || math.Abs(got.CNY-1.00000105) > 1e-12 {
		t.Fatal(got)
	}
}

func TestThinkingSessions(t *testing.T) {
	var wg sync.WaitGroup
	for _, input := range []int64{1, 17} {
		s := &session.Session{WorkDir: t.TempDir()}
		s.Append(schema.Message{Role: schema.RoleAssistant, Content: "old", Usage: schema.NewUsage(700, 800)})
		wg.Go(func() {
			n := 0
			model := script(func(_ context.Context, _ []schema.Message, d []schema.ToolDefinition) (*schema.Message, error) {
				n++
				if (n == 1) != (d == nil) {
					t.Error("unexpected stage")
				}
				return &schema.Message{Role: schema.RoleAssistant, Content: "ok", Usage: schema.NewUsage(input, 1)}, nil
			})
			agent := engine.NewAgentEngine(observability.NewCostTracker(model, "deepseek-flash", s), tools.NewRegistry(), s.WorkDir, true, false)
			if err := agent.Handle(t.Context(), s, "check", nil); err != nil {
				t.Error(err)
			}
			if got := s.UsageSnapshot(); n != 2 || got.PromptTokens != 2*input || got.CompletionTokens != 2 || math.Abs(got.CNY-float64(input+1)*0.3e-6) > 1e-12 {
				t.Error(n, got)
			}
		})
	}
	wg.Wait()
}
