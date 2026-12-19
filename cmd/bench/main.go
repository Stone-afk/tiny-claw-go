// Command bench evaluates the built-in exercises. Use -offline for a local
// pipeline check. The default mode makes billable requests.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/stone/tiny-claw-go/internal/eval"
	"github.com/stone/tiny-claw-go/internal/provider"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, "")
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out io.Writer, root string) int {
	flags := flag.NewFlagSet("bench", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	offline := flags.Bool("offline", false, "use deterministic answers")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		fmt.Fprintln(out, "usage: bench [-offline]")
		return 2
	}
	r := eval.BenchmarkRunner{Model: "deepseek-flash", Mode: "offline", Factory: eval.Offline}
	if !*offline {
		var err error
		r, err = online()
		if err != nil {
			fmt.Fprintln(out, err)
			return 2
		}
	}
	r.Output = out
	r.Root = root
	return score(ctx, r, eval.Cases())
}

func score(ctx context.Context, r eval.BenchmarkRunner, cases []eval.TestCase) int {
	for _, v := range r.RunSuite(ctx, cases) {
		if !v.Passed {
			return 1
		}
	}
	if ctx.Err() != nil {
		return 1
	}
	return 0
}

func online() (eval.BenchmarkRunner, error) {
	r := eval.BenchmarkRunner{Mode: "online", Model: strings.TrimSpace(os.Getenv("LLM_MODEL"))}
	key := strings.TrimSpace(os.Getenv("LLM_API_KEY"))
	if key == "" {
		return r, errors.New("LLM_API_KEY is required")
	}
	if r.Model == "" {
		r.Model = "deepseek-flash"
	}
	protocol := strings.ToLower(strings.TrimSpace(os.Getenv("LLM_PROTOCOL")))
	model := strings.ToLower(r.Model)
	family := ""
	switch {
	case strings.HasPrefix(model, "claude-"):
		family = "anthropic"
	case strings.HasPrefix(model, "deepseek-"), strings.HasPrefix(model, "gpt-"):
		family = "openai"
	}
	if protocol == "" {
		protocol = family
	}
	if (protocol != "openai" && protocol != "anthropic") || (family != "" && protocol != family) {
		return r, errors.New("set LLM_PROTOCOL to openai or anthropic matching LLM_MODEL")
	}
	base := strings.TrimSpace(os.Getenv("LLM_BASE_URL"))
	if base == "" && strings.HasPrefix(model, "deepseek-") {
		base = "https://api.deepseek.com"
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return r, errors.New("set LLM_BASE_URL to the selected service endpoint")
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || net.ParseIP(host).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return r, errors.New("LLM_BASE_URL requires HTTPS except on loopback")
	}
	if (host == "api.anthropic.com" && protocol != "anthropic") || ((host == "api.openai.com" || host == "api.deepseek.com") && protocol != "openai") {
		return r, errors.New("LLM_BASE_URL conflicts with LLM_PROTOCOL")
	}
	r.Factory = func(eval.TestCase) (provider.LLMProvider, error) {
		if protocol == "anthropic" {
			return provider.NewAnthropicProvider(key, base, r.Model), nil
		}
		return provider.NewOpenAIProvider(key, base, r.Model), nil
	}
	return r, nil
}
