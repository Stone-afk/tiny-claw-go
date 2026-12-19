package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/eval"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestConfigErrors(t *testing.T) {
	for _, key := range []string{"LLM_API_KEY", "LLM_PROTOCOL", "LLM_MODEL", "LLM_BASE_URL"} {
		t.Setenv(key, "")
	}
	var out bytes.Buffer
	if run(t.Context(), nil, &out, t.TempDir()) == 0 || !strings.Contains(out.String(), "LLM_API_KEY") {
		t.Fatal(out.String())
	}
	t.Setenv("LLM_API_KEY", "secret")
	for _, args := range [][]string{{"-invalid"}, {"-offline", "extra"}} {
		if run(t.Context(), args, &out, t.TempDir()) == 0 {
			t.Fatal(args)
		}
	}
	for _, v := range [][3]string{{"other", "", ""}, {"claude-test", "openai", ""}, {"gpt-test", "anthropic", ""}, {"deepseek-flash", "bad", ""}, {"gpt-test", "", "http://invalid.example"}, {"other", "openai", "https://user:secret@example.com"}} {
		t.Setenv("LLM_MODEL", v[0])
		t.Setenv("LLM_PROTOCOL", v[1])
		t.Setenv("LLM_BASE_URL", v[2])
		if _, err := online(); err == nil {
			t.Fatal(v)
		}
	}
	if strings.Contains(out.String(), "secret") {
		t.Fatal(out.String())
	}
}

func TestProtocols(t *testing.T) {
	for _, model := range []string{"claude-test", "gpt-test"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if model == "claude-test" {
				if r.URL.Path != "/v1/messages" {
					t.Error(r.URL.Path)
				}
				fmt.Fprint(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"ok"}]}`)
			} else {
				if r.URL.Path != "/chat/completions" {
					t.Error(r.URL.Path)
				}
				fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
			}
		}))
		defer srv.Close()
		t.Setenv("LLM_PROTOCOL", "")
		t.Setenv("LLM_BASE_URL", srv.URL)
		t.Setenv("LLM_MODEL", model)
		t.Setenv("LLM_API_KEY", "fake")
		r, err := online()
		if err != nil {
			t.Fatal(err)
		}
		p, err := r.Factory(eval.TestCase{})
		if err != nil {
			t.Fatal(err)
		}
		msg, err := p.Generate(t.Context(), []schema.Message{{Role: schema.RoleUser, Content: "hello"}}, nil)
		if err != nil || msg.Content != "ok" {
			t.Fatal(err, msg)
		}
	}
}

type empty struct{}

func (empty) Generate(context.Context, []schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
	return &schema.Message{Role: schema.RoleAssistant, Content: "secret"}, nil
}
func TestExit(t *testing.T) {
	var out bytes.Buffer
	t.Setenv("LLM_PROTOCOL", "invalid")
	if run(t.Context(), []string{"-offline"}, &out, t.TempDir()) != 0 || !strings.Contains(out.String(), "total=2 passed=2 rate=100%") {
		t.Fatal(out.String())
	}
	r := eval.BenchmarkRunner{Output: &out, Root: t.TempDir(), Factory: func(tc eval.TestCase) (provider.LLMProvider, error) {
		if tc.ID == "config" {
			return empty{}, nil
		}
		return eval.Offline(tc)
	}}
	out.Reset()
	if score(t.Context(), r, eval.Cases()) == 0 || !strings.Contains(out.String(), "rate=50%") || strings.Contains(out.String(), "secret") {
		t.Fatal(out.String())
	}
	out.Reset()
	if score(t.Context(), r, nil) != 0 || !strings.Contains(out.String(), "total=0 passed=0 rate=N/A CNY=0") {
		t.Fatal(out.String())
	}
}
