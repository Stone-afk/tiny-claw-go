package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

// BashRunner must finish all writes and reap its child before returning.
type BashRunner func(ctx context.Context, workDir, command string, dst io.Writer) error
type BashTool struct {
	dir      string
	identity os.FileInfo
	run      BashRunner
}

type BashError struct {
	Kind       string
	Truncated  bool
	diagnostic string
}

func (e *BashError) Error() string {
	s := "bash: " + e.Kind
	if e.Truncated {
		s += " [已截断]"
	}
	return s
}

func (e *BashError) Unwrap() error {
	switch e.Kind {
	case "timeout":
		return context.DeadlineExceeded
	case "canceled":
		return context.Canceled
	}
	return nil
}

func bashFailure(ctx context.Context, err error, truncated bool) *BashError {
	var exit *exec.ExitError
	var safe *BashError
	kind := "start"
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	switch {
	case errors.Is(err, context.Canceled):
		kind = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		kind = "timeout"
	case errors.As(err, &exit):
		kind = "exit"
	case errors.Is(err, exec.ErrWaitDelay), errors.Is(err, io.ErrClosedPipe), errors.Is(err, io.ErrShortWrite), errors.Is(err, syscall.EPIPE):
		kind = "wait"
	case errors.As(err, &safe):
		switch safe.Kind {
		case "input", "workspace", "start", "exit", "wait", "output":
			kind = safe.Kind
		}
	}
	return &BashError{Kind: kind, Truncated: truncated}
}

func NewBashTool(workDir string) (*BashTool, error) {
	return NewBashToolWithRunner(workDir, RunLocalBash)
}

func NewBashToolWithRunner(workDir string, runner BashRunner) (*BashTool, error) {
	if runner == nil {
		return nil, &BashError{Kind: "input"}
	}
	info := workspaceInfo(workDir)
	if info == nil {
		return nil, &BashError{Kind: "workspace"}
	}
	return &BashTool{workDir, info, runner}, nil
}

func workspaceInfo(dir string) os.FileInfo {
	if !filepath.IsAbs(dir) {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	return info
}

func (*BashTool) Name() string { return "bash" }

func (t *BashTool) Definition() schema.ToolDefinition {
	return stringDefinition(t.Name(), "在本地工作区运行受限命令", "command")
}

func allowed(command string) bool { return command == "pwd" || command == "go version" }

func (t *BashTool) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	out, _, err := t.ExecutePreview(ctx, raw)
	return out, err
}

// ExecutePreview keeps truncation independent of any marker in the output.
func (t *BashTool) ExecutePreview(ctx context.Context, raw json.RawMessage) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return "", false, bashFailure(ctx, nil, false)
	}
	cmd := stringFields(raw, "command")["command"]
	if !allowed(cmd) {
		return "", false, &BashError{Kind: "input"}
	}
	if !os.SameFile(t.identity, workspaceInfo(t.dir)) {
		return "", false, &BashError{Kind: "workspace"}
	}
	var buf commandPreview
	if ctx.Err() != nil {
		return "", false, bashFailure(ctx, nil, false)
	}
	err := t.run(ctx, t.dir, cmd, &buf)
	truncated := buf.n > previewLimit
	if err != nil || ctx.Err() != nil {
		failure := bashFailure(ctx, err, truncated)
		if failure.Kind == "exit" || failure.Kind == "timeout" {
			// Only retain known phrases. Never carry command arguments or paths.
			out, _, _ := buf.result()
			for _, pattern := range safeDiagnostics {
				if match := pattern.FindString(out); match != "" {
					failure.diagnostic = strings.Clone(match)
					break
				}
			}
		}
		return "", truncated, failure
	}
	return buf.result()
}

// Permission denial takes precedence over other output from the same command.
var safeDiagnostics = []*regexp.Regexp{
	regexp.MustCompile(`(?i)permission denied`),
	regexp.MustCompile(`(?i)command not found`),
	regexp.MustCompile(`(?i)syntax error`),
}

// The last three bytes are lookahead only for a rune starting in the prefix.
type commandPreview struct {
	mu   sync.Mutex
	data [previewLimit + utf8.UTFMax - 1]byte
	n    int
}

func (p *commandPreview) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n += copy(p.data[p.n:], b)
	return len(b), nil
}

func (p *commandPreview) result() (string, bool, error) {
	truncated := p.n > previewLimit
	end := 0
	for end < min(p.n, previewLimit) {
		r, n := utf8.DecodeRune(p.data[end:p.n])
		if r == utf8.RuneError && n == 1 {
			return "", truncated, &BashError{Kind: "output", Truncated: truncated}
		}
		if end+n > previewLimit {
			break
		}
		end += n
	}
	out := string(p.data[:end])
	if truncated {
		out += "\n[已截断]"
	}
	return out, truncated, nil
}

// This demo trusts the registered local Go installation, never a user GOROOT.
const trustedGo = "/usr/local/opt/go@1.25/bin/go"

func trustedProgram(path, reference, dir string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	expected, err := os.Stat(reference)
	if err != nil || !os.SameFile(info, expected) {
		return false
	}
	root := workspaceInfo(dir)
	for _, parent := range []string{filepath.Dir(path), filepath.Dir(resolved)} {
		if os.SameFile(root, workspaceInfo(parent)) {
			return false
		}
	}
	return true
}

func RunLocalBash(ctx context.Context, workDir, command string, dst io.Writer) (result error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return bashFailure(ctx, nil, false)
	}
	if !allowed(command) || dst == nil {
		return &BashError{Kind: "input"}
	}
	if workspaceInfo(workDir) == nil {
		return &BashError{Kind: "workspace"}
	}
	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	if cmd.Err != nil || !trustedProgram(cmd.Path, "/bin/bash", workDir) {
		return &BashError{Kind: "start"}
	}
	goPath, err := exec.LookPath("go")
	if err != nil || !trustedProgram(goPath, trustedGo, workDir) {
		return &BashError{Kind: "start"}
	}
	goPath, err = filepath.EvalSymlinks(trustedGo)
	if err != nil {
		return &BashError{Kind: "start"}
	}
	home := workDir
	if command == "go version" {
		// Go 1.25 on Darwin can start a telemetry child that outlives
		// go version. Disable it before launch in a fresh, private HOME.
		home, err = os.MkdirTemp(workDir, ".go-home-")
		if err != nil {
			return &BashError{Kind: "workspace"}
		}
		defer func() {
			if os.RemoveAll(home) != nil {
				result = errors.Join(result, &BashError{Kind: "workspace"})
			}
		}()
		telemetry := filepath.Join(home, "Library", "Application Support", "go", "telemetry")
		if os.MkdirAll(telemetry, 0700) != nil || os.WriteFile(filepath.Join(telemetry, "mode"), []byte("off\n"), 0600) != nil {
			return &BashError{Kind: "workspace"}
		}
	}
	cmd.Path = "/bin/bash"
	cmd.Dir = workDir
	cmd.Env = []string{"PATH=" + filepath.Dir(goPath) + ":/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + workDir, "LC_ALL=C", "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off"}
	// A shared comparable pointer makes os/exec use a single output pipe.
	combined := &struct{ io.Writer }{dst}
	cmd.Stdout, cmd.Stderr = combined, combined
	return runCommand(ctx, cmd)
}

func runCommand(ctx context.Context, cmd *exec.Cmd) error {
	cmd.WaitDelay = 250 * time.Millisecond
	if err := cmd.Start(); err != nil {
		return bashFailure(ctx, &BashError{Kind: "start"}, false)
	}
	// Wait also reports errors copying stdout/stderr after a successful exit.
	err := cmd.Wait()
	if ctx.Err() != nil {
		return bashFailure(ctx, nil, false)
	}
	if err != nil {
		if cmd.ProcessState != nil && !cmd.ProcessState.Success() {
			return &BashError{Kind: "exit"}
		}
		return &BashError{Kind: "wait"}
	}
	return nil
}
