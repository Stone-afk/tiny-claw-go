package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestMockUsesObservation(t *testing.T) {
	model := mockProvider{}
	history := []schema.Message{{Role: schema.RoleUser, Content: `a "quote"`}}
	defs := echoRegistry().GetAvailableTools()
	plan, err := model.Generate(context.Background(), history, nil)
	if err != nil || plan == nil || plan.Role != schema.RoleAssistant || plan.Content == "" || len(plan.ToolCalls) != 0 || plan.ToolCallID != "" {
		t.Fatalf("plan=%#v err=%v", plan, err)
	}
	history = append(history, *plan)
	reply, err := model.Generate(context.Background(), history, defs)
	if err != nil || len(reply.ToolCalls) != 1 {
		t.Fatalf("reply=%#v err=%v", reply, err)
	}
	result := echoRegistry().Execute(context.Background(), reply.ToolCalls[0])
	if result.IsError || result.Output != `a "quote"` || result.ToolCallID != reply.ToolCalls[0].ID {
		t.Fatalf("result=%#v", result)
	}
	history = append(history, *reply, schema.Message{Role: schema.RoleUser, Content: "changed tool output", ToolCallID: result.ToolCallID}, schema.Message{Role: schema.RoleUser, Content: "unrelated", ToolCallID: "other"})
	plan, err = model.Generate(context.Background(), history, []schema.ToolDefinition{})
	if err != nil || plan == nil || plan.Role != schema.RoleAssistant || plan.Content == "" || len(plan.ToolCalls) != 0 || plan.ToolCallID != "" {
		t.Fatalf("second plan=%#v err=%v", plan, err)
	}
	history = append(history, *plan)
	final, err := model.Generate(context.Background(), history, defs)
	if err != nil || final.Content != "changed tool output" || len(final.ToolCalls) != 0 {
		t.Fatalf("final=%#v err=%v", final, err)
	}
	if model.actions != 2 {
		t.Fatalf("actions=%d, want 2", model.actions)
	}
}

func TestEchoRegistryErrors(t *testing.T) {
	for _, tt := range []struct{ name, args string }{
		{"missing", `{"text":"x"}`}, {"echo", `{`}, {"echo", `{"text":42}`}, {"echo", `{}`}, {"echo", `null`}, {"echo", `{"text":null}`},
	} {
		result := echoRegistry().Execute(context.Background(), schema.ToolCall{ID: "A", Name: tt.name, Arguments: json.RawMessage(tt.args)})
		if !result.IsError || result.ToolCallID != "A" || result.Output == "" {
			t.Fatalf("call=%#v result=%#v", tt, result)
		}
	}
}

func TestEchoRegistryRequiresExactTextKey(t *testing.T) {
	for _, tt := range []struct {
		args, output string
		failed       bool
	}{
		{`{"TEXT":"value"}`, "", true},
		{`{"text":"actual","TEXT":"ignored"}`, "actual", false},
		{`{"TEXT":"ignored","text":"actual"}`, "actual", false},
		{`{"text":null,"TEXT":"value"}`, "", true},
		{`{"text":"","extra":{"items":[1,true]}}`, "", false},
		{`{"text":"actual","TEXT":42}`, "actual", false},
		{`{"text":"actual","extra":1e400}`, "actual", false},
	} {
		t.Run(tt.args, func(t *testing.T) {
			result := echoRegistry().Execute(context.Background(), schema.ToolCall{ID: "case", Name: "echo", Arguments: json.RawMessage(tt.args)})
			if result.ToolCallID != "case" || result.IsError != tt.failed || !tt.failed && result.Output != tt.output {
				t.Fatalf("result=%#v", result)
			}
		})
	}
}

func cliTestEnv() []string {
	env := []string{"GOPROXY=off", "GOSUMDB=off", "LC_ALL=C"}
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "GOCACHE", "GOMODCACHE", "GOPATH"} {
		env = append(env, key+"="+os.Getenv(key))
	}
	return env
}

func buildTestCLI(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "claw")
	cmd := exec.Command("go", "build", "-o", binary, ".")
	cmd.Env = cliTestEnv()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}
	return binary
}

func runTestCLI(t *testing.T, binary string, settings []string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(cliTestEnv(), settings...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func echoRegistry() tools.Registry {
	r := tools.NewRegistry()
	r.Register(echoTool{})
	return r
}

func TestWeatherArguments(t *testing.T) {
	r := tools.NewRegistry()
	r.Register(weatherTool{})
	for _, s := range []string{`{}`, `{"city":null}`, `{"CITY":"x"}`, `{"city":" "}`, `{"city":1}`} {
		if !r.Execute(t.Context(), schema.ToolCall{Name: "get_weather", Arguments: json.RawMessage(s)}).IsError {
			t.Fatal(s)
		}
	}
	if got := r.Execute(t.Context(), schema.ToolCall{Name: "get_weather", Arguments: json.RawMessage(`{"city":" x ","extra":1e400}`)}); got.Output != " x （模拟）：晴，25°C" {
		t.Fatal(got)
	}
}

func TestReadObservation(t *testing.T) {
	model := mockProvider{}
	defs := []schema.ToolDefinition{{Name: "read_file"}}
	old := schema.Message{Role: schema.RoleUser, ToolCallID: "read-1", Content: "OLD"}
	h := []schema.Message{{Role: schema.RoleUser, Content: "prompt"}, old}
	first, err := model.Generate(t.Context(), h, defs)
	if err != nil || len(first.ToolCalls) != 3 {
		t.Fatal(first, err)
	}
	for i, path := range []string{"a.txt", "b.txt", "c.txt"} {
		call := first.ToolCalls[i]
		if call.ID != fmt.Sprintf("read-%d", i+1) || call.Name != "read_file" || string(call.Arguments) != fmt.Sprintf(`{"path":%q}`, path) {
			t.Fatal(call)
		}
	}
	h = append(h, *first)
	missing := model
	if _, err := missing.Generate(t.Context(), h, defs); err == nil {
		t.Fatal("accepted stale observation")
	}
	h = append(h, schema.Message{Role: schema.RoleUser, ToolCallID: "read-1", Content: "CHANGED"},
		schema.Message{Role: schema.RoleUser, ToolCallID: "read-2", Content: "B"},
		schema.Message{Role: schema.RoleUser, ToolCallID: "read-3", Content: "C"})
	final, err := model.Generate(t.Context(), h, defs)
	if err != nil || final.Content != "CHANGED\nB\nC" {
		t.Fatal(final, err)
	}
}

type failingSample struct {
	io.WriteCloser
	stage string
}

func (f failingSample) Write(p []byte) (int, error) {
	if f.stage == "write" {
		return 0, errors.New("private")
	}
	return f.WriteCloser.Write(p)
}

func (f failingSample) Close() error {
	err := f.WriteCloser.Close()
	if f.stage == "close" {
		return errors.New("private")
	}
	return err
}

func TestDemoLifecycle(t *testing.T) {
	seen := map[string]bool{}
	for _, stage := range []string{"mkdir", "create", "write", "close", "open", "cancel", "cleanup", "success", "retry"} {
		t.Run(stage, func(t *testing.T) {
			ops := demoFiles()
			parent := t.TempDir()
			fault := errors.New("private")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if stage == "cancel" {
				cancel()
			}
			ops.mkdir = func() (string, error) {
				if stage == "mkdir" {
					return "", fault
				}
				return os.MkdirTemp(parent, "demo-")
			}
			create := ops.create
			ops.create = func(path string) (io.WriteCloser, error) {
				if stage == "create" {
					return nil, fault
				}
				f, err := create(path)
				return failingSample{f, stage}, err
			}
			var tool *tools.ReadFileTool
			var written string
			ops.open = func(dir string) (*tools.ReadFileTool, error) {
				if stage == "open" {
					return nil, fault
				}
				path := filepath.Join(dir, "a.txt")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatal("mode")
				}
				written = string(data)
				if seen[written] || !regexp.MustCompile(`^a\.txt-[0-9a-f]{32}$`).MatchString(written) {
					t.Fatal("marker")
				}
				seen[written] = true
				tool, err = tools.NewReadFileTool(dir)
				return tool, err
			}
			ops.remove = func(dir string) error {
				if tool != nil {
					if _, err := tool.Execute(t.Context(), json.RawMessage(`{"path":"a.txt"}`)); err == nil {
						t.Fatal("root still open")
					}
				}
				err := os.RemoveAll(dir)
				if stage == "cleanup" {
					return fault
				}
				return err
			}
			runs := 0
			err := withDemo(ops, func(dir string, r tools.Registry) error {
				runs++
				if ctx.Err() != nil {
					return ctx.Err()
				}
				got := r.Execute(ctx, schema.ToolCall{ID: "read-1", Name: "read_file", Arguments: json.RawMessage(`{"path":"a.txt"}`)})
				if got.IsError || got.Output != written || got.ToolCallID != "read-1" {
					t.Fatal("sample mismatch")
				}
				return nil
			})
			ok := stage == "success" || stage == "retry"
			if (err == nil) != ok || err != nil && strings.Contains(err.Error(), "private") || runs != 0 && tool == nil || tool != nil && runs != 1 {
				t.Fatal(err, runs)
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatal("residue")
			}
		})
	}
}

func TestLocalLifecycle(t *testing.T) {
	for _, failure := range []string{"", "remove", "cancel", "extra", "exit", "truncated", "short", "cancel-short", "cancel-output", "open", "stale"} {
		t.Run("failure="+failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			fs := demoFiles()
			var disk string
			calls, removed := 0, 0
			fs.remove = func(dir string) error {
				removed++
				b, err := os.ReadFile(filepath.Join(dir, "demo/status.txt"))
				if failure != "open" && err != nil {
					t.Fatal(err)
				}
				disk = string(b)
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				if failure == "remove" {
					return errors.New("PRIVATE")
				}
				if failure == "cancel" {
					cancel()
				}
				return nil
			}
			if failure == "open" {
				fs.open = func(string) (*tools.ReadFileTool, error) { return nil, errors.New("PRIVATE") }
			}
			if failure == "stale" {
				fs.open = func(dir string) (*tools.ReadFileTool, error) {
					other := t.TempDir()
					if err := os.Mkdir(filepath.Join(other, "demo"), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(other, "demo/status.txt"), bytes.Repeat([]byte("x"), 39), 0600); err != nil {
						t.Fatal(err)
					}
					return tools.NewReadFileTool(other)
				}
			}
			const version = "go version go9.87 test/abc\n"
			runner := func(ctx context.Context, dir, command string, w io.Writer) error {
				calls++
				if command != "go version" {
					t.Fatal(command)
				}
				io.WriteString(w, version)
				switch failure {
				case "extra":
					io.WriteString(w, "PRIVATE")
				case "exit":
					return &tools.BashError{Kind: "exit"}
				case "truncated":
					io.WriteString(w, strings.Repeat("PRIVATE", 2000))
				}
				return nil
			}
			var buf bytes.Buffer
			var dst io.Writer = &buf
			if failure == "short" {
				dst = shortOutput{}
			} else if failure == "cancel-short" {
				dst = shortOutput{cancel}
			} else if failure == "cancel-output" {
				dst = cancelOutput(cancel)
			}
			err := runLocal(ctx, fs, runner, dst)
			if (failure == "cancel-output" || failure == "cancel-short") && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel during final write: got %v, want context.Canceled", err)
			}
			wantCalls := 1
			if failure == "open" || failure == "stale" {
				wantCalls = 0
			}
			if removed != 1 || calls != wantCalls {
				t.Fatal(removed, calls)
			}
			if failure == "" {
				if err != nil || len(disk) != 39 || buf.String() != "文件 demo/status.txt\n读回 "+disk+"\n版本 "+version {
					t.Fatal(buf.String(), err)
				}
			} else if err == nil || buf.Len() != 0 || strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), "已截断") != (failure == "truncated") {
				t.Fatal(err, buf.String())
			}
		})
	}
}

type cancelOutput context.CancelFunc

func (cancel cancelOutput) Write(p []byte) (int, error) {
	cancel()
	return len(p), nil
}

type shortOutput struct{ cancel context.CancelFunc }

func (w shortOutput) Write(p []byte) (int, error) {
	if w.cancel != nil {
		w.cancel()
	}
	return len(p) - 1, nil
}

func TestDemoGuard(t *testing.T) {
	for _, bad := range []string{"extra", "argument", "answer", "missing", "duplicate", "stale", "forged", "failed", "reentry"} {
		d := newSession("value", func() error { return nil })
		reply := d.script()
		switch bad {
		case "extra":
			reply.ToolCalls = append(reply.ToolCalls, reply.ToolCalls[0])
		case "argument":
			reply.ToolCalls[0].Arguments[0] = '!'
		case "answer":
			reply.Content = "done"
		}
		if bad == "extra" || bad == "argument" || bad == "answer" {
			if d.approve(reply, 0) == nil {
				t.Fatal(bad)
			}
			continue
		}
		if err := d.approve(reply, 0); err != nil {
			t.Fatal(err)
		}
		d.result = &schema.ToolResult{ToolCallID: "W", Output: "demo/status.txt"}
		obs := schema.Message{Role: schema.RoleUser, ToolCallID: "W", Content: "demo/status.txt"}
		h := []schema.Message{*reply, obs}
		switch bad {
		case "missing":
			h = h[:1]
		case "duplicate":
			h = append(h, obs)
		case "stale":
			d.start = len(h)
		case "forged":
			h[1].Content = "other"
		case "failed":
			d.result.IsError = true
		case "reentry":
			if !d.Execute(t.Context(), reply.ToolCalls[0]).IsError {
				t.Fatal(bad)
			}
		}
		if _, err := d.Generate(t.Context(), h, nil); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestVersionObservationSource(t *testing.T) {
	for _, change := range []bool{false, true} {
		d := newSession("marker", func() error { return nil })
		d.step = 2
		actual := "go version go1.26.4 darwin/amd64\n"
		b, err := tools.NewBashToolWithRunner(t.TempDir(), func(_ context.Context, _, _ string, w io.Writer) error {
			_, err := io.WriteString(w, actual)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		d.Register(checkedTool{b, d})
		reply, err := d.Generate(t.Context(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		result := d.Execute(t.Context(), reply.ToolCalls[0])
		if result.IsError || result.Output != actual {
			t.Fatal(result)
		}
		obs := schema.Message{Role: schema.RoleUser, ToolCallID: "V", Content: result.Output}
		if change {
			obs.Content = "go version go1.26.5 darwin/amd64\n"
		}
		_, err = d.Generate(t.Context(), []schema.Message{*reply, obs}, nil)
		if change && (err == nil || d.done) || !change && (err != nil || !d.done || d.observed[2] != actual) {
			t.Fatal(change, err)
		}
	}
	if err := versionOnly(t.Context(), t.TempDir(), "pwd", io.Discard); err == nil {
		t.Fatal("demo accepted pwd")
	}
}

func TestLocalDiagnostic(t *testing.T) {
	for _, mode := range []string{"exit", "runner-timeout", "parent-timeout", "parent-cancel", "cancel-cleanup"} {
		for _, n := range []int{8000, 8001} {
			t.Run(fmt.Sprintf("%s-%d", mode, n), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
				defer cancel()
				fs := demoFiles()
				calls, removed := 0, 0
				fs.remove = func(dir string) error {
					removed++
					err := os.RemoveAll(dir)
					if mode == "cancel-cleanup" {
						return errors.New("PRIVATE")
					}
					return err
				}
				var out bytes.Buffer
				runner := func(child context.Context, dir, cmd string, w io.Writer) error {
					calls++
					if cmd != "go version" {
						t.Fatal("unexpected command")
					}
					io.WriteString(w, "PRIVATE"+strings.Repeat("X", n-7))
					switch mode {
					case "parent-timeout":
						<-child.Done()
						return child.Err()
					case "parent-cancel", "cancel-cleanup":
						cancel()
						return child.Err()
					case "runner-timeout":
						return context.DeadlineExceeded
					default:
						return &tools.BashError{Kind: "exit"}
					}
				}
				err := runLocal(ctx, fs, runner, &out)
				t.Logf("error=%v calls=%d cleanup=%d summaryBytes=%d", err, calls, removed, out.Len())
				if err == nil || calls != 1 || removed != 1 || out.Len() != 0 || strings.Contains(err.Error(), "PRIVATE") {
					t.Fatal("unexpected result")
				}
				if mode == "cancel-cleanup" && !strings.Contains(err.Error(), "删除演示目录失败") {
					t.Error("missing cleanup failure")
				}
				if !strings.Contains(err.Error(), "查询版本失败") {
					t.Error("missing step")
				}
				if ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
					t.Error("lost parent error")
				}
				if strings.Contains(err.Error(), "已截断") != (n > 8000) {
					t.Error("local truncation flag mismatch")
				}
			})
		}
	}
}

func TestLocalCleanupOrder(t *testing.T) {
	for _, failure := range []string{"mkdir", "open", "read", "write", "remove", "read write remove"} {
		t.Run(failure, func(t *testing.T) {
			parent := t.TempDir()
			sibling := filepath.Join(parent, "sibling")
			if err := os.Mkdir(sibling, 0700); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(sibling)
			if err != nil {
				t.Fatal(err)
			}
			fs := demoFiles()
			fault := errors.New("PRIVATE")
			var dir string
			var events []string
			fs.mkdir = func() (string, error) {
				if failure == "mkdir" {
					return "", fault
				}
				var err error
				dir, err = os.MkdirTemp(parent, "demo-")
				return dir, err
			}
			if failure == "open" {
				fs.open = func(string) (*tools.ReadFileTool, error) { return nil, fault }
			}
			fs.closeRoot = func(c io.Closer) error {
				name := "write"
				if _, ok := c.(*tools.ReadFileTool); ok {
					name = "read"
				}
				events = append(events, name)
				if err := c.Close(); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(failure, name) {
					return fault
				}
				return nil
			}
			fs.remove = func(path string) error {
				if path != dir || dir == "" {
					t.Fatal("wrong cleanup target")
				}
				events = append(events, "remove")
				if strings.Contains(failure, "remove") {
					return fault
				}
				return os.RemoveAll(path)
			}
			var out bytes.Buffer
			runner := func(_ context.Context, _, _ string, w io.Writer) error {
				events = append(events, "run")
				_, err := io.WriteString(w, "go version go1.25 darwin/amd64\n")
				return err
			}
			err = runLocal(t.Context(), fs, runner, &out)
			want := "run read write remove"
			switch failure {
			case "mkdir":
				want = ""
			case "open":
				want = "write remove"
			}
			t.Logf("events=%v err=%v", events, err)
			if strings.Join(events, " ") != want || out.Len() != 0 || err == nil || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal(events, err)
			}
			for stage, msg := range map[string]string{"mkdir": "创建演示目录失败", "open": "打开读目录失败", "read": "关闭读目录失败", "write": "关闭写目录失败", "remove": "删除演示目录失败"} {
				if strings.Contains(err.Error(), msg) != strings.Contains(failure, stage) {
					t.Error(stage, err)
				}
			}
			after, e := os.Stat(sibling)
			if e != nil || !os.SameFile(before, after) {
				t.Fatal("sibling changed")
			}
			if dir != "" {
				_, e = os.Stat(dir)
				if strings.Contains(failure, "remove") {
					if e != nil {
						t.Fatal(e)
					}
				} else if !os.IsNotExist(e) {
					t.Fatal("residue")
				}
			}
		})
	}
}

func TestLocalVersionDeliveryFailure(t *testing.T) {
	for _, cause := range []error{nil, io.ErrClosedPipe, io.ErrShortWrite} {
		fs := demoFiles()
		var out, received bytes.Buffer
		calls, removed := 0, 0
		fs.remove = func(dir string) error { removed++; return os.RemoveAll(dir) }
		err := runLocal(t.Context(), fs, func(ctx context.Context, dir, cmd string, w io.Writer) error {
			calls++
			if cause != nil {
				io.WriteString(w, "go version go1.25 darwin/amd64\n")
				return cause
			}
			r, p := io.Pipe()
			r.Close()
			defer p.Close()
			return versionOnly(ctx, dir, cmd, io.MultiWriter(&received, p))
		}, &out)
		if cause == nil && !releaseLine.Match(received.Bytes()) {
			t.Fatal("missing child output")
		}
		if err == nil || !strings.Contains(err.Error(), "进程收尾失败") || out.Len() != 0 || calls != 1 || removed != 1 {
			t.Fatal(err, calls, removed, out.Len())
		}
	}
}

func TestCLIUsage(t *testing.T) {
	binary := buildTestCLI(t)
	for _, tt := range []struct {
		name, model, second, status, total string
		fail                               bool
	}{
		{"known", "deepseek-flash", `,"usage":{"prompt_tokens":180,"completion_tokens":10}`, "已估价", "input=280 output=30 CNY=0.0000465", false},
		{"unknown", "custom", "", "缺报价", "input=100 output=20 CNY=缺报价", false},
		{"missing", "deepseek-flash", "", "缺用量", "input=100 output=20 CNY=0.0000180", false},
		{"failure", "deepseek-flash", "", "请求失败", "input=100 output=20 CNY=0.0000180", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n++
				w.Header().Set("Content-Type", "application/json")
				if n == 1 {
					fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"A","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hidden-city\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":20}}`)
				} else if tt.fail {
					http.Error(w, "hidden-failure", 400)
				} else {
					fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"answer"}}]%s}`, tt.second)
				}
			}))
			defer server.Close()
			out, logs, err := runTestCLI(t, binary, []string{"LLM_API_KEY=hidden-key", "LLM_PROTOCOL=openai", "LLM_BASE_URL=" + server.URL, "LLM_MODEL=" + tt.model}, "-prompt", "hidden-prompt")
			if (err != nil) != tt.fail || (!tt.fail && out != "answer\n") || strings.Contains(logs, "hidden-") || strings.Count(logs, "latency=") != 2 || strings.Count(logs, "会话合计") != 1 || !strings.Contains(logs, tt.status) || !strings.Contains(logs, "会话合计 "+tt.total) {
				t.Fatal(out, logs, err)
			}
		})
	}
}

func TestCLIInvalidInputs(t *testing.T) {
	bin := buildTestCLI(t)
	for _, args := range [][]string{nil, {"-prompt", "   "}, {"-prompt", "x", "-dir", "missing"}, {"-prompt", "x", "-dir", bin}, {"-prompt", "x", "-session", " "}, {"-prompt", "x", "extra"}} {
		out, logs, err := runTestCLI(t, bin, []string{"CLAW_LOCAL_DEMO=1"}, args...)
		if err == nil || out != "" || strings.Contains(logs, "LLM_API_KEY") || (!strings.Contains(logs, "usage:") && !strings.Contains(logs, "workspace")) {
			t.Fatal(args, err, logs)
		}
	}
	for _, env := range [][]string{nil, {"LLM_API_KEY=secret", "LLM_PROTOCOL=anthropic"}, {"LLM_API_KEY=secret", "LLM_BASE_URL=http://invalid.example"}} {
		out, logs, err := runTestCLI(t, bin, env, "-prompt", "x")
		if err == nil || out != "" || !strings.Contains(logs, "LLM_") || strings.Contains(logs, "secret") {
			t.Fatal(err, logs)
		}
	}
}

func TestCLIProtocols(t *testing.T) {
	bin := buildTestCLI(t)
	for _, protocol := range []string{"openai", "anthropic"} {
		t.Run(protocol, func(t *testing.T) {
			root := t.TempDir()
			dir, id, prompt := root, "cli_default_session", "  summarize \"today\"\n "
			args := []string{}
			if protocol == "anthropic" {
				dir, id, prompt = filepath.Join(root, "space here"), "custom", "列出项目依赖"
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				args = []string{"-dir", "space here", "-session", id}
				put(t, root, "AGENTS.md", "OUTSIDE")
			}
			put(t, dir, "AGENTS.md", "INSIDE")
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				var req struct {
					Messages []struct {
						Role    string
						Content json.RawMessage
					}
					Tools  []json.RawMessage
					System json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				raw, _ := json.Marshal(req)
				encoded, _ := json.Marshal(prompt)
				if len(req.Tools) != 4 || !bytes.Contains(raw, []byte("PLAN.md")) || !bytes.Contains(raw, []byte("INSIDE")) || bytes.Contains(raw, []byte("OUTSIDE")) || bytes.Count(raw, encoded) != 1 {
					t.Error("bad workspace or task")
				}
				for _, tool := range []string{"read_file", "write_file", "edit_file", "bash"} {
					if !bytes.Contains(raw, []byte(tool)) {
						t.Error(tool)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if protocol == "anthropic" {
					fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"answer"}]}`)
				} else {
					fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"answer"}}]}`)
				}
			}))
			cmd := exec.Command(bin, append(args, "-prompt", prompt)...)
			cmd.Dir = root
			cmd.Env = append(cliTestEnv(), "LLM_API_KEY=fake-key", "LLM_PROTOCOL="+protocol, "LLM_MODEL=custom", "LLM_BASE_URL="+server.URL)
			var logs bytes.Buffer
			cmd.Stderr = &logs
			out, err := cmd.Output()
			server.Close()
			if err != nil || requests != 1 || string(out) != "answer\n" || strings.Contains(logs.String(), "fake-key") || strings.Contains(logs.String(), "INSIDE") {
				t.Fatal(err, requests, string(out), logs.String())
			}
			checkTrace(t, dir, id, nil, nil, false)
		})
	}
}

func TestCLIWorkspaceBoundary(t *testing.T) {
	bin := buildTestCLI(t)
	root := t.TempDir()
	dir := filepath.Join(root, "work")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, root, "private", "outside-marker")
	if err := os.Symlink("../private", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	calls := []schema.ToolCall{
		{ID: "1", Name: "read_file", Arguments: json.RawMessage(`{"path":"link"}`)},
		{ID: "2", Name: "write_file", Arguments: json.RawMessage(`{"path":"../private","content":"changed"}`)},
		{ID: "3", Name: "edit_file", Arguments: json.RawMessage(`{"path":"link","old_text":"marker","new_text":"changed"}`)},
		{ID: "4", Name: "bash", Arguments: json.RawMessage(`{"command":"ls"}`)},
	}
	turn := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || bytes.Contains(body, []byte("outside-marker")) {
			t.Error("outside content reached provider")
		}
		w.Header().Set("Content-Type", "application/json")
		if turn == len(calls) {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"stopped"}}]}`)
			return
		}
		c := calls[turn]
		turn++
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":%q,"type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, c.ID, c.Name, c.Arguments)
	}))
	out, logs, err := runTestCLI(t, bin, []string{"LLM_API_KEY=fake", "LLM_BASE_URL=" + server.URL}, "-dir", dir, "-prompt", "check workspace")
	server.Close()
	if err != nil || out != "stopped\n" || strings.Count(logs, "failed=true") != len(calls) || read(t, root, "private") != "outside-marker" {
		t.Fatal(err, out, logs)
	}
}

func TestDemoIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, ".", "AGENTS.md", "DECOY")
	var out bytes.Buffer
	if err := withDemo(demoFiles(), func(dir string, r tools.Registry) error {
		agent := engine.NewAgentEngine(&mockProvider{}, r, dir, true, false)
		return agent.Handle(t.Context(), terminalSession(dir), "read samples", &terminalReporter{out: &out, diagnostics: io.Discard})
	}); err != nil || !regexp.MustCompile("^a\\.txt-[0-9a-f]{32}\\nb\\.txt-[0-9a-f]{32}\\nc\\.txt-[0-9a-f]{32}\\n$").MatchString(out.String()) {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := runLocal(t.Context(), demoFiles(), versionOnly, &out); err != nil || !strings.Contains(out.String(), "版本 go version go") {
		t.Fatal(err, out.String())
	}
}
