package eval

import (
	"context"
	"errors"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type generate func(context.Context, []schema.Message) (*schema.Message, error)

func (f generate) Generate(ctx context.Context, h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
	return f(ctx, h)
}

func TestAttempts(t *testing.T) {
	tc := Cases()[0]
	n := 0
	r := BenchmarkRunner{Root: t.TempDir(), Model: "deepseek-flash", Factory: func(tc TestCase) (provider.LLMProvider, error) {
		n++
		switch n {
		case 2:
			return &demo{}, nil
		case 3:
			return nil, errors.New("secret")
		}
		return Offline(tc)
	}}
	bad := tc
	bad.Setup = func(context.Context, string) error { return errors.New("secret") }
	v := r.RunSuite(t.Context(), []TestCase{tc, tc, bad, tc, tc})
	if !v[0].Passed || v[1].Passed || v[0].WorkDir == v[1].WorkDir || v[0].Trace == v[1].Trace || v[1].TotalCostCNY != .000018 || v[0].TotalCostCNY != .000036 || v[2].Stage != "setup" || v[3].Stage != "factory" || v[2].Trace != "" || !v[4].Passed {
		t.Fatal(v)
	}
}

func TestTurns(t *testing.T) {
	for _, limit := range []int{1, 2} {
		tc := Cases()[0]
		tc.MaxTurns = limit
		calls := 0
		r := BenchmarkRunner{Root: t.TempDir(), Model: "deepseek-flash", Factory: func(tc TestCase) (provider.LLMProvider, error) {
			p, _ := Offline(tc)
			return generate(func(ctx context.Context, h []schema.Message) (*schema.Message, error) {
				calls++
				if calls > 1 {
					return nil, errors.New("secret")
				}
				return p.Generate(ctx, h, nil)
			}), nil
		}}
		v := r.RunSuite(t.Context(), []TestCase{tc})[0]
		if v.Stage != "engine" || calls != limit || v.TotalCostCNY != .000018 || v.Trace == "" || strings.Contains(v.Error, "secret") || (v.Error == engine.ErrTurnLimit.Error()) != (limit == 1) {
			t.Fatal(v, calls)
		}
	}
}

func TestCancellation(t *testing.T) {
	tc := Cases()[0]
	slow := tc
	slow.Timeout = 50 * time.Millisecond
	slow.Validate = func(ctx context.Context, dir string) error { <-ctx.Done(); return nil }
	r := BenchmarkRunner{Root: t.TempDir(), Model: "other", Factory: Offline}
	v := r.RunSuite(t.Context(), []TestCase{slow, tc})
	if v[0].Error != context.DeadlineExceeded.Error() || !v[1].Passed || !v[1].Unpriced {
		t.Fatal(v)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, a := range r.RunSuite(ctx, []TestCase{tc, tc}) {
		if a.Passed || a.WorkDir != "" {
			t.Fatal(a)
		}
	}
}

func TestThirdCase(t *testing.T) {
	tc := TestCase{ID: "third", TaskPrompt: "third prompt", Writable: "answer", Validate: func(_ context.Context, dir string) error {
		for _, path := range []string{"../other", "math.go", ".claw/grade"} {
			if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
				return errors.New("unexpected write")
			}
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "answer")); err != nil || string(raw) != "ok" {
			return errors.New("missing answer")
		}
		return nil
	}}
	first := true
	r := BenchmarkRunner{Root: t.TempDir(), Factory: func(TestCase) (provider.LLMProvider, error) {
		return generate(func(_ context.Context, h []schema.Message) (*schema.Message, error) {
			m := &schema.Message{Role: schema.RoleAssistant, Content: "Done"}
			if first {
				first = false
				if h[len(h)-1].Content != tc.TaskPrompt {
					t.Fatal(h)
				}
				for _, path := range []string{"../other", "math.go", ".claw/grade", "answer"} {
					m.ToolCalls = append(m.ToolCalls, schema.ToolCall{ID: path, Name: "write_file", Arguments: []byte(`{"path":"` + path + `","content":"ok"}`)})
				}
			}
			return m, nil
		}), nil
	}}
	if _, err := Offline(tc); err == nil {
		t.Fatal("demo accepted third case")
	}
	v := r.RunSuite(t.Context(), []TestCase{tc})[0]
	if !v.Passed || !v.MissingUsage {
		t.Fatal(v)
	}
}

func TestGraderProcess(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LLM_API_KEY", "secret")
	data, code, err := runCommand(t.Context(), dir, "sh", "-c", `echo "$LLM_API_KEY"; exit 7`)
	if err != nil || code != 7 || string(data) != "\n" {
		t.Fatal(code, err)
	}
	if _, _, err := runCommand(t.Context(), dir, "sh", "-c", "head -c 1100000 /dev/zero"); err == nil {
		t.Fatal("overflow")
	}
	if _, code, err := runCommand(t.Context(), dir, "./missing"); err == nil || code != -1 {
		t.Fatal("startup")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, _, err = runCommand(ctx, dir, "sh", "-c", "(sleep .3; touch leaked) & wait")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	time.Sleep(350 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "leaked")); !os.IsNotExist(err) {
		t.Fatal("child survived")
	}
}
