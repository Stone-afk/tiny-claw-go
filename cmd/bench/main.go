// Command bench evaluates the built-in exercises. Use -offline for a local
// pipeline check. The default mode makes billable requests.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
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
	name, newModel, err := provider.FromEnv()
	if err != nil {
		return eval.BenchmarkRunner{}, err
	}
	return eval.BenchmarkRunner{Mode: "online", Model: name, Factory: func(eval.TestCase) (provider.LLMProvider, error) { return newModel(), nil }}, nil
}
