package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
)

const versionArgs = `{"command":"go version"}`

func TestRealBash(t *testing.T) {
	expected, err := exec.Command("go", "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		dir := t.TempDir()
		b, err := NewBashTool(dir)
		if err != nil {
			t.Fatal(err)
		}
		out, err := b.Execute(t.Context(), []byte(`{"command":"pwd"}`))
		a, _ := os.Stat(dir)
		p, e := os.Stat(strings.TrimSuffix(out, "\n"))
		if err != nil || e != nil || !os.SameFile(a, p) {
			t.Fatal("pwd", err)
		}
		out, err = b.Execute(t.Context(), []byte(versionArgs))
		if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
			t.Fatalf("unexpected workspace residue: %v %v", entries, e)
		}
		if err != nil || out != string(expected) {
			t.Fatal(out, err)
		}
	}
}

func TestBashReject(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	runner := func(context.Context, string, string, io.Writer) error { calls++; return nil }
	for _, p := range []string{"", ".", dir + "/missing"} {
		if _, err := NewBashToolWithRunner(p, runner); err == nil {
			t.Fatal(p)
		}
	}
	if _, err := NewBashToolWithRunner(dir, nil); err == nil {
		t.Fatal("nil runner")
	}
	b, err := NewBashToolWithRunner(dir, runner)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{}`, `{"Command":"pwd"}`, `{"command":null}`, `{"command":"pwd","command":"pwd"}`, `{"command":"pwd","dir":""}`, `{"command":"pwd"}{}`, `{"command":""}`, `{"command":" "}`, `{"command":"pwd "}`, `{"command":"go version\n"}`, `{"command":"pwd; pwd"}`, `{"command":"pwd|pwd"}`, `{"command":"$(pwd)"}`} {
		if _, err := b.Execute(t.Context(), []byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Execute(ctx, []byte(versionArgs)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Execute(t.Context(), []byte(versionArgs)); err == nil || calls != 0 {
		t.Fatal(err, calls)
	}
}

func TestBashPreview(t *testing.T) {
	for _, tc := range []struct {
		n          int
		tail, want string
		bad        bool
	}{
		{7999, "", "", false}, {8000, "", "", false}, {8001, "", "\n[已截断]", false}, {1 << 20, "", "\n[已截断]", false},
		{7997, "中", "中", false}, {7999, "中", "\n[已截断]", false}, {8000, "\xff", "\n[已截断]", false}, {7999, "\xe4\xff", "", true}, {7999, "\xe4", "", true}, {7998, "😀", "\n[已截断]", false},
	} {
		input := strings.Repeat("a", tc.n)
		b, err := NewBashToolWithRunner(t.TempDir(), func(ctx context.Context, _, _ string, w io.Writer) error {
			if end, ok := ctx.Deadline(); !ok || time.Until(end) > 30*time.Second {
				t.Fatal("deadline")
			}
			if n, e := io.WriteString(w, input); n != len(input) || e != nil {
				t.Fatal(n, e)
			}
			for _, c := range []byte(tc.tail) {
				w.Write([]byte{c})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := b.Execute(t.Context(), []byte(versionArgs))
		if tc.bad {
			var be *BashError
			if got != "" || !errors.As(err, &be) || be.Kind != "output" || be.Truncated != (tc.n+len(tc.tail) > 8000) {
				t.Fatal(err)
			}
		} else if err != nil || got != input[:min(8000, tc.n)]+tc.want {
			t.Fatal(tc.n, len(got), err)
		}
	}
}

func TestBashFailures(t *testing.T) {
	for _, kind := range []string{"exit", "wait", "start", "timeout", "canceled", "short", "pipe", "broken"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if kind == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 100*time.Millisecond)
				defer stop()
			}
			calls := 0
			b, err := NewBashToolWithRunner(t.TempDir(), func(ctx context.Context, _, _ string, w io.Writer) error {
				calls++
				if calls == 3 {
					io.WriteString(w, "ok")
					return nil
				}
				var wg sync.WaitGroup
				for range 2 {
					wg.Go(func() { io.WriteString(w, strings.Repeat("PRIVATE", 1000)) })
				}
				wg.Wait()
				switch kind {
				case "short":
					return fmt.Errorf("PRIVATE: %w", io.ErrShortWrite)
				case "pipe":
					return fmt.Errorf("PRIVATE: %w", io.ErrClosedPipe)
				case "broken":
					return fmt.Errorf("PRIVATE: %w", syscall.EPIPE)
				case "wait":
					return exec.ErrWaitDelay
				case "exit":
					return exec.Command("/usr/bin/false").Run()
				case "canceled":
					cancel()
				case "timeout":
					<-ctx.Done()
				}
				return errors.New("PRIVATE")
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := b.Execute(ctx, []byte(versionArgs))
			var be *BashError
			want := kind
			if kind == "short" || kind == "pipe" || kind == "broken" {
				want = "wait"
			}
			if got != "" || !errors.As(err, &be) || be.Kind != want || !be.Truncated || strings.Contains(err.Error(), "PRIVATE") || !strings.Contains(err.Error(), "已截断") {
				t.Fatal(kind, err)
			}
			if kind == "timeout" || kind == "canceled" {
				if !errors.Is(err, ctx.Err()) {
					t.Fatal(err)
				}
				return
			}
			r := NewRegistry()
			r.Register(b)
			failure := "tool execution failed"
			if kind == "exit" {
				failure = "bash: exit [已截断]"
			}
			for _, id := range []string{"F", "G"} {
				v := r.Execute(t.Context(), schema.ToolCall{ID: id, Name: "bash", Arguments: []byte(versionArgs)})
				if v.ToolCallID != id || v.IsError != (id == "F") || v.Output != map[string]string{"F": failure, "G": "ok"}[id] {
					t.Fatal(v)
				}
			}
		})
	}
}

func TestBashEnvironment(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "bash")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho PRIVATE\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASH_ENV", script)
	t.Setenv("GOROOT", dir)
	b, err := NewBashTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := b.Execute(t.Context(), []byte(versionArgs)); err != nil || !strings.HasPrefix(out, "go version go") {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if _, err := b.Execute(t.Context(), []byte(versionArgs)); err == nil {
		t.Fatal("shadowed bash")
	}
}

func TestControlledProcess(t *testing.T) {
	b, err := NewBashToolWithRunner(t.TempDir(), func(ctx context.Context, dir, _ string, dst io.Writer) error {
		cmd := exec.CommandContext(ctx, "/bin/bash", "-c", "echo 'go version go1.25 darwin/amd64'; echo PRIVATE >&2; exit 3")
		cmd.Dir = dir
		cmd.Env = []string{"LC_ALL=C"}
		cmd.Stdout, cmd.Stderr = dst, dst
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 3 {
			t.Fatal("process not reaped")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := b.Execute(t.Context(), []byte(versionArgs))
	var be *BashError
	if got != "" || !errors.As(err, &be) || be.Kind != "exit" || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal(got, err)
	}
}

func TestCommandWaitDelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// The shell exits while a child retains stdout. FD 3 reports its result
	// independently of the output pipe. FD 4 releases it only after Wait.
	report, send, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()
	defer send.Close()
	gate, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	defer release.Close()
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", `
 (read -t 4 token <&4 || exit 1
  if ! /bin/bash -c 'printf late' 2>/dev/null; then printf closed >&3; fi) &
 printf ready
 `)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"LC_ALL=C"}
	cmd.ExtraFiles = []*os.File{send, gate}
	var output strings.Builder
	cmd.Stdout = &output
	start := time.Now()
	err = runCommand(ctx, cmd)
	elapsed := time.Since(start)
	send.Close()
	gate.Close()
	if _, e := io.WriteString(release, "done\n"); e != nil {
		t.Fatal(e)
	}
	if e := report.SetReadDeadline(time.Now().Add(5 * time.Second)); e != nil {
		t.Fatal(e)
	}
	result, e := io.ReadAll(report)
	t.Logf("state=%v wait=%v elapsed=%v pipe=%q", cmd.ProcessState, err, elapsed, result)
	var be *BashError
	if e != nil || string(result) != "closed" || !cmd.ProcessState.Success() || !errors.As(err, &be) || be.Kind != "wait" || elapsed >= 4*time.Second || output.String() != "ready" {
		t.Fatal(e, err, output.String())
	}
}

func TestCommandStartFailure(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), filepath.Join(t.TempDir(), "missing"))
	var be *BashError
	if err := runCommand(t.Context(), cmd); !errors.As(err, &be) || be.Kind != "start" || cmd.Process != nil {
		t.Fatal(err)
	}
}

type failingSink struct {
	data  bytes.Buffer
	cause error
}

func (s *failingSink) Write(b []byte) (int, error) {
	s.data.Write(b)
	if s.cause == nil {
		return len(b) - 1, nil
	}
	return 0, s.cause
}

func TestOutputDeliveryFailure(t *testing.T) {
	for _, cmd := range []string{"pwd", "go version"} {
		dir := t.TempDir()
		var control bytes.Buffer
		if err := RunLocalBash(t.Context(), dir, cmd, &control); err != nil || control.Len() == 0 {
			t.Fatal(err)
		}
		for _, cause := range []error{nil, io.ErrClosedPipe, errors.New("PRIVATE")} {
			sink := &failingSink{cause: cause}
			err := RunLocalBash(t.Context(), dir, cmd, sink)
			var be *BashError
			if !errors.As(err, &be) || be.Kind != "wait" || !bytes.Equal(control.Bytes(), sink.data.Bytes()) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal(cmd, cause, err)
			}
			if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
				t.Fatal(entries, e)
			}
		}
	}
}

func TestBashExitStatus(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		err       error
		want      string
	}{
		{"real exit 7", "", nil, "bash: exit"},
		{"diagnostic", "/private/token: command not found PRIVATE", &BashError{Kind: "exit"}, "bash: exit\ncommand not found"},
		{"timeout", "PRIVATE syntax error /secret", context.DeadlineExceeded, "bash: timeout\nsyntax error"},
		{"invalid", "\xffPRIVATE", context.DeadlineExceeded, "bash: timeout"},
		{"truncated", "permission denied" + strings.Repeat("私", 3000), &BashError{Kind: "exit"}, "bash: exit [已截断]\npermission denied"},
		{"priority", "syntax error: /private: Permission denied", &BashError{Kind: "exit"}, "bash: exit\nPermission denied"},
		{"private", "token=PRIVATE", &BashError{Kind: "exit"}, "bash: exit"},
		{"cancel", "syntax error", context.Canceled, "tool execution failed"},
		{"success", "syntax error", nil, "syntax error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			b, err := NewBashToolWithRunner(t.TempDir(), func(ctx context.Context, dir, _ string, w io.Writer) error {
				calls++
				if tc.name == "real exit 7" {
					cmd := exec.CommandContext(ctx, "/bin/bash", "-c", "exit 7")
					cmd.Dir = dir
					cmd.Env = []string{"LC_ALL=C"}
					cmd.Stdout = w
					cmd.Stderr = w
					return cmd.Run()
				}
				io.WriteString(w, tc.out)
				return tc.err
			})
			must(t, err)
			r := NewRegistry()
			r.Register(b)
			got := r.Execute(t.Context(), schema.ToolCall{ID: "test", Name: "bash", Arguments: []byte(versionArgs)})
			if calls != 1 || got.ToolCallID != "test" || got.IsError != (tc.name != "success") || got.Output != tc.want {
				t.Fatal(calls, got)
			}
		})
	}
}
