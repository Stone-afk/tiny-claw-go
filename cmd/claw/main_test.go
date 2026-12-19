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

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestCLIInputs(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, ""},
		{"spaces", []string{"", ""}, " "}, {"path", []string{"hello.txt"}, "hello.txt"},
		{"multiple", []string{"你好", "tiny-claw-go"}, "你好 tiny-claw-go"},
		{"empty", []string{""}, ""},
		{"quotes", []string{`a "quote"`, "line\nbreak"}, "a \"quote\" line\nbreak"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command("go", append([]string{"run", "."}, tt.args...)...)
			cmd.Env = cliTestEnv()
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("run: %v\n%s", err, stderr.String())
			}
			want := "tiny-claw-go 启动\n"
			if tt.want != "" {
				want += tt.want + "\n"
			}
			markerCall, count := `开始 "echo"`, 1
			if tt.args == nil {
				markerCall, count = `开始 "read_file"`, 3
				if !demoOutput.MatchString(stdout.String()) {
					t.Fatal("missing demo result")
				}
			} else if stdout.String() != want {
				t.Fatalf("stdout=%q want=%q", stdout.String(), want)
			}
			if len(tt.args) > 0 && (strings.Count(stderr.String(), "status=缺用量") != 4 || strings.Count(stderr.String(), "会话合计") != 1) {
				t.Fatal(stderr.String())
			}
			for _, marker := range []string{"stage=Thinking", "stage=Action", "正在规划"} {
				if strings.Count(stderr.String(), marker) != 2 {
					t.Fatalf("marker=%q stderr=%q", marker, stderr.String())
				}
			}
			if strings.Count(stderr.String(), markerCall) != count || !strings.Contains(stderr.String(), "tool_seq=1 is_error=false") || !strings.Contains(stderr.String(), "round=2") || !strings.Contains(stderr.String(), "task complete") {
				t.Fatalf("stderr=%q", stderr.String())
			}
		})
	}
}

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

func runTestCLI(t *testing.T, binary, config string, settings []string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = t.TempDir()
	if config != "" {
		if err := os.WriteFile(filepath.Join(cmd.Dir, "config.local.yaml"), []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd.Env = append(cliTestEnv(), settings...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func TestCLIConfiguration(t *testing.T) {
	binary := buildTestCLI(t)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; http.Error(w, "unexpected", 400) }))
	defer server.Close()
	for _, tt := range []struct{ protocol, config, want string }{
		{"", "LLM_API_KEY: fake-key", ""}, {"", "LLM_API_KEY: [fake-key", ""},
		{"unknown", "", "LLM_PROTOCOL"},
		{"openai", "", "config.local.yaml"},
		{"anthropic", "LLM_API_KEY: '  '", "LLM_API_KEY"},
		{"openai", "LLM_API_KEY: [fake-key", "config.local.yaml"},
	} {
		t.Run(tt.protocol+tt.want, func(t *testing.T) {
			out, logs, err := runTestCLI(t, binary, tt.config, []string{"LLM_PROTOCOL=" + tt.protocol, "LLM_API_KEY=fake-key", "LLM_BASE_URL=" + server.URL})
			if strings.Contains(out+logs, "fake-key") {
				t.Fatal("credential leaked")
			}
			if tt.want == "" {
				if err != nil || !demoOutput.MatchString(out) || strings.Count(logs, "stage=Thinking") != 2 {
					t.Fatalf("offline result err=%v", err)
				}
			} else if err == nil || !strings.Contains(logs, tt.want) {
				t.Fatalf("expected configuration error for %s, err=%v", tt.want, err)
			}
		})
	}
	if requests != 0 {
		t.Fatalf("configuration sent %d requests", requests)
	}
}

func TestCLIWeatherProtocols(t *testing.T) {
	binary := buildTestCLI(t)
	for _, protocol := range []string{"openai", "anthropic"} {
		for _, tt := range []struct {
			name, tool, arguments, prompt string
			args                          []string
			invalid                       bool
		}{
			{"default", "get_weather", `{"city":"北京"}`, "北京", nil, false},
			{"custom", "get_weather", `{"city":"北京"}`, "custom prompt", []string{"custom", "prompt"}, false},
			{"missing city", "get_weather", `{}`, "北京", nil, true},
			{"blank city", "get_weather", `{"city":" "}`, "北京", nil, true},
			{"wrong city type", "get_weather", `{"city":42}`, "北京", nil, true},
			{"unknown tool", "other", `{"city":"北京"}`, "北京", nil, true},
		} {
			t.Run(protocol+"/"+tt.name, func(t *testing.T) {
				requests := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					path := "/override/chat/completions"
					if protocol == "anthropic" {
						path = "/override/v1/messages"
					}
					if r.URL.Path != path {
						t.Errorf("path=%s", r.URL.Path)
					}
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					if body["model"] != "custom-model" {
						t.Error("model override lost")
					}
					tools, ok := body["tools"].([]any)
					if !ok || len(tools) != 1 {
						t.Error("expected one tool")
						return
					}
					tool := tools[0].(map[string]any)
					schemaKey := "input_schema"
					if protocol == "openai" {
						tool = tool["function"].(map[string]any)
						schemaKey = "parameters"
					}
					definition := tool[schemaKey].(map[string]any)
					required, _ := json.Marshal(definition["required"])
					if tool["name"] != "get_weather" || string(required) != `["city"]` {
						t.Error("weather declaration missing")
					}
					messages := body["messages"].([]any)
					w.Header().Set("Content-Type", "application/json")
					if requests == 1 {
						encoded, _ := json.Marshal(messages)
						if !strings.Contains(string(encoded), tt.prompt) {
							t.Error("prompt missing")
						}
						if tt.name == "default" && !strings.Contains(string(encoded), "跑步") {
							t.Error("default running question missing")
						}
						if protocol == "openai" {
							fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"weather-1","type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, tt.tool, tt.arguments)
						} else {
							fmt.Fprintf(w, `{"role":"assistant","content":[{"type":"tool_use","id":"weather-1","name":%q,"input":%s}]}`, tt.tool, tt.arguments)
						}
						return
					}
					last := messages[len(messages)-1].(map[string]any)
					var id, observation string
					if protocol == "openai" {
						id, _ = last["tool_call_id"].(string)
						observation, _ = last["content"].(string)
					} else {
						block := last["content"].([]any)[0].(map[string]any)
						id, _ = block["tool_use_id"].(string)
						observation, _ = block["content"].([]any)[0].(map[string]any)["text"].(string)
					}
					if id != "weather-1" || observation == "" {
						t.Error("missing correlated observation")
					}
					if tt.invalid {
						if strings.Contains(observation, "25°C") {
							t.Error("invalid city returned weather")
						}
					} else if !strings.Contains(observation, "模拟") || !strings.Contains(observation, "晴") || !strings.Contains(observation, "25°C") {
						t.Error("simulated weather missing")
					}
					if protocol == "openai" {
						fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"weather answer"}}]}`)
					} else {
						fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"weather answer"}]}`)
					}
				}))
				defer server.Close()
				out, logs, err := runTestCLI(t, binary, "LLM_API_KEY: fake-key", []string{"LLM_PROTOCOL=" + protocol, "LLM_BASE_URL=" + server.URL + "/override", "LLM_MODEL=custom-model"}, tt.args...)
				actions, thinking, executions := strings.Count(logs, "stage=Action"), strings.Count(logs, "stage=Thinking"), strings.Count(logs, `tool_seq=1`)
				if strings.Contains(out+logs, "fake-key") {
					t.Fatal("credential leaked")
				}
				if err != nil || out != "tiny-claw-go 启动\nweather answer\n" || requests != 2 || actions != 2 || thinking != 0 || executions != 1 || !strings.Contains(logs, fmt.Sprintf("is_error=%t", tt.invalid)) {
					t.Fatalf("err=%v requests=%d Action=%d Thinking=%d tools=%d", err, requests, actions, thinking, executions)
				}
				t.Logf("protocol=%s case=%s Action=%d Thinking=%d tools=%d exit=0", protocol, tt.name, actions, thinking, executions)
			})
		}
	}
}

func TestLLMDefaults(t *testing.T) {
	for _, key := range []string{"LLM_BASE_URL", "LLM_MODEL"} {
		t.Setenv(key, "")
	}
	t.Chdir(t.TempDir())
	t.Setenv("LLM_API_KEY", "ignored-env-value")
	if err := os.WriteFile("config.local.yaml", []byte("LLM_API_KEY: 'fake-key' # local"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, protocol := range []string{"openai", "anthropic"} {
		t.Setenv("LLM_PROTOCOL", protocol)
		config, err := loadLLMConfig()
		want := "https://api.deepseek.com"
		if protocol == "anthropic" {
			want += "/anthropic"
		}
		if err != nil || config.apiKey != "fake-key" || config.baseURL != want || config.model != "deepseek-flash" || config.protocol != protocol {
			t.Fatal("incorrect offline configuration defaults")
		}
	}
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

var demoOutput = regexp.MustCompile("^tiny-claw-go 启动\na\\.txt-[0-9a-f]{32}\nb\\.txt-[0-9a-f]{32}\nc\\.txt-[0-9a-f]{32}\n$")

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

func TestWeatherBatch(t *testing.T) {
	for _, demo := range []string{"1", "edit"} {
		t.Run(demo, func(t *testing.T) { testWeatherBatch(t, demo) })
	}
}

func testWeatherBatch(t *testing.T, demo string) {
	binary := measuredCLI(t)
	for _, protocol := range []string{"openai", "anthropic"} {
		for _, bad := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/missingID=%t", protocol, bad), func(t *testing.T) {
				dir := t.TempDir()
				for file, value := range map[string]string{"hello.txt": "FORBIDDEN", "config.local.yaml": "LLM_API_KEY: fake-key"} {
					if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0600); err != nil {
						t.Fatal(err)
					}
				}
				requests := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					raw, err := io.ReadAll(r.Body)
					if err != nil || bytes.Contains(raw, []byte("FORBIDDEN")) || bytes.Contains(raw, []byte("fake-key")) {
						t.Error("unsafe request")
					}
					var body struct {
						Tools    []map[string]any
						Messages []map[string]any
						Thinking struct{ Type string }
					}
					if json.Unmarshal(raw, &body) != nil || body.Thinking.Type != "disabled" {
						t.Error("invalid request")
					}
					if len(body.Tools) != 1 {
						t.Error("expected only weather")
						return
					}
					tool := body.Tools[0]
					if protocol == "openai" {
						tool, _ = tool["function"].(map[string]any)
					}
					if tool["name"] != "get_weather" {
						t.Error("unexpected tool")
					}
					w.Header().Set("Content-Type", "application/json")
					if requests == 1 {
						id := "G"
						if bad {
							id = ""
						}
						if protocol == "openai" {
							fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"F","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}},{"id":"W","type":"function","function":{"name":"write_file","arguments":"{\"path\":\"hello.txt\",\"content\":\"x\"}"}},{"id":"V","type":"function","function":{"name":"bash","arguments":"{\"command\":\"go version\"}"}},{"id":%q,"type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"北京\"}"}}]}}]}`, id)
						} else {
							fmt.Fprintf(w, `{"role":"assistant","content":[{"type":"tool_use","id":"F","name":"read_file","input":{"path":"hello.txt"}},{"type":"tool_use","id":"W","name":"write_file","input":{"path":"hello.txt","content":"x"}},{"type":"tool_use","id":"V","name":"bash","input":{"command":"go version"}},{"type":"tool_use","id":%q,"name":"get_weather","input":{"city":"北京"}}]}`, id)
						}
						return
					}
					msgs := body.Messages
					last := msgs[len(msgs)-1]
					if protocol == "openai" {
						for i, id := range []string{"F", "W", "V"} {
							prev := msgs[len(msgs)-4+i]
							if prev["tool_call_id"] != id || prev["content"] != "unknown tool" {
								t.Error("local tool available")
							}
						}
						prev := msgs[len(msgs)-4]
						if prev["role"] != "tool" || last["role"] != "tool" || prev["tool_call_id"] != "F" || last["tool_call_id"] != "G" || prev["content"] != "unknown tool" || last["content"] != "北京（模拟）：晴，25°C" {
							t.Error("wrong tool messages")
						}
						fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
					} else {
						blocks := last["content"].([]any)
						if last["role"] != "user" || len(blocks) != 4 {
							t.Error("wrong grouping")
							return
						}
						for i, id := range []string{"F", "W", "V", "G"} {
							b := blocks[i].(map[string]any)
							if b["type"] != "tool_result" || b["tool_use_id"] != id || b["content"].([]any)[0].(map[string]any)["text"] != []string{"unknown tool", "unknown tool", "unknown tool", "北京（模拟）：晴，25°C"}[i] {
								t.Error("wrong observation")
							}
						}
						fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"ok"}]}`)
					}
				}))
				cmd := exec.Command(binary)
				cmd.Dir = dir
				cov := t.TempDir()
				cmd.Env = append(cliTestEnv(), "GOCOVERDIR="+cov, "CLAW_LOCAL_DEMO="+demo, "LLM_PROTOCOL="+protocol, "LLM_BASE_URL="+server.URL)
				out, err := cmd.CombinedOutput()
				server.Close()
				checkLocalCounts(t, cov, 0, 0, 0)
				if data, e := os.ReadFile(filepath.Join(dir, "hello.txt")); e != nil || string(data) != "FORBIDDEN" {
					t.Fatal("target changed")
				}
				logs := string(out)
				if strings.Contains(logs, "FORBIDDEN") || strings.Contains(logs, "fake-key") {
					t.Fatal("leak")
				}
				if bad {
					if err == nil || requests != 1 || strings.Contains(logs, "tool_seq=") {
						t.Fatal("invalid batch dispatched")
					}
				} else if err != nil || requests != 2 || !strings.Contains(logs, `tool_seq=1 is_error=true`) || !strings.Contains(logs, `tool_seq=4 is_error=false`) || strings.Count(logs, `开始 "未知工具"`) != 3 || !strings.Contains(logs, `开始 "get_weather"`) {
					t.Fatal("batch failed", err, requests)
				}
			})
		}
	}
}

func TestDemoCreationFailure(t *testing.T) {
	binary := buildTestCLI(t)
	dir := t.TempDir()
	out, logs, err := runTestCLI(t, binary, "", []string{"TMPDIR=" + filepath.Join(dir, "missing")})
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || out != "tiny-claw-go 启动\n" || strings.Contains(logs, dir) || strings.Contains(logs, "stage=") || !strings.Contains(logs, "cannot create demo workspace") {
		t.Fatal("unexpected initialization result", err)
	}
	for _, args := range [][]string{nil, {"hello.txt"}, {""}} {
		out, logs, err = runTestCLI(t, binary, "invalid: [", []string{"TMPDIR=" + dir, "LLM_PROTOCOL="}, args...)
		if err != nil || strings.Count(logs, "stage=Action") != 2 || strings.Count(logs, "stage=Thinking") != 2 {
			t.Fatal("offline retry", err)
		}
		if len(args) == 0 {
			if !demoOutput.MatchString(out) {
				t.Fatal("missing marker")
			}
		} else {
			want := "tiny-claw-go 启动\n"
			if args[0] != "" {
				want += args[0] + "\n"
			}
			if !strings.Contains(logs, `开始 "echo"`) || out != want {
				t.Fatal("wrong echo")
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatal("workspace retained")
		}
	}
}

// Measure the actual CLI in a fresh coverage directory per invocation.
// Positive controls also catch stale probes after source changes.
func measuredCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claw")
	cmd := exec.Command("go", "build", "-cover", "-covermode=atomic", "-coverpkg=.,github.com/stone/tiny-claw-go/internal/tools", "-o", bin, ".")
	cmd.Env = cliTestEnv()
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	return bin
}

func checkLocalCounts(t *testing.T, dir string, read, local, edit int) {
	t.Helper()
	profile := filepath.Join(dir, "counts")
	if b, err := exec.Command("go", "tool", "covdata", "textfmt", "-i="+dir, "-o="+profile).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	data, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, block := range strings.Split(string(data), "\n") {
		file, span, ok := strings.Cut(block, ":")
		if !ok || file == "mode" {
			continue
		}
		var line, col, end, last, stmts, n int
		if _, err := fmt.Sscanf(span, "%d.%d,%d.%d %d %d", &line, &col, &end, &last, &stmts, &n); err != nil {
			t.Fatal(err)
		}
		key := fmt.Sprintf("%s:%d", filepath.Base(file), line)
		if _, ok := counts[key]; !ok {
			counts[key] = n
		}
	}
	for file, probes := range map[string]map[string]int{
		"read_file.go":  {"func NewReadFileTool(": min(read, 1), "func (t *ReadFileTool) Execute(": read, "t.root.OpenFile(": read},
		"edit_file.go":  {"func NewEditFileTool(": edit, "func (t *EditFileTool) Execute(": edit},
		"write_file.go": {"func NewWriteFileTool(": local + edit, "func (t *WriteFileTool) Execute(": local + edit, "t.root.WriteFile(": local + edit},
		"bash.go":       {"func NewBashToolWithRunner(": local + edit, "func (t *BashTool) ExecutePreview(": local, "func RunLocalBash(": local, "exec.CommandContext(": local, "func runCommand(": local},
	} {
		src, err := os.ReadFile(filepath.Join("../../internal/tools", file))
		if err != nil {
			t.Fatal(err)
		}
		for probe, want := range probes {
			prefix, _, ok := strings.Cut(string(src), probe)
			if !ok {
				t.Fatal("missing probe", probe)
			}
			key := fmt.Sprintf("%s:%d", file, 1+strings.Count(prefix, "\n"))
			if n, found := counts[key]; !found || n != want {
				t.Errorf("%s %s count=%d found=%t want=%d", key, probe, n, found, want)
			}
		}
	}
	t.Logf("checked read=%d write=%d bash execution=%d edit=%d", read, local+edit, local, edit)
}

func TestLocalEntry(t *testing.T) {
	binary := measuredCLI(t)
	for _, v := range []string{"", "0", "true", " 1", "1 ", "1", "edit"} {
		for _, args := range [][]string{nil, {""}, {"a", "b"}} {
			t.Run(fmt.Sprintf("switch=%q/argc=%d", v, len(args)), func(t *testing.T) {
				dir := t.TempDir()
				env := []string{"GOCOVERDIR=" + dir}
				if v != "" {
					env = append(env, "CLAW_LOCAL_DEMO="+v)
				}
				out, _, err := runTestCLI(t, binary, "", env, args...)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case len(args) > 0:
					checkLocalCounts(t, dir, 0, 0, 0)
					want := "tiny-claw-go 启动\n"
					if text := strings.Join(args, " "); text != "" {
						want += text + "\n"
					}
					if out != want {
						t.Fatal(out)
					}
				case v == "edit":
					checkLocalCounts(t, dir, 1, 0, 1)
					if out != "tiny-claw-go 启动\n"+expectedPorts {
						t.Fatal(out)
					}
				case v == "1":
					checkLocalCounts(t, dir, 1, 1, 0)
				default:
					checkLocalCounts(t, dir, 3, 0, 0)
					if !demoOutput.MatchString(out) {
						t.Fatal(out)
					}
				}
			})
		}
	}
	env := []string{"CLAW_LOCAL_DEMO=1"}
	for _, p := range []string{"bad", "openai", "anthropic"} {
		dir := t.TempDir()
		out, _, err := runTestCLI(t, binary, "", append(env, "LLM_PROTOCOL="+p, "GOCOVERDIR="+dir))
		if err == nil || out != "tiny-claw-go 启动\n" {
			t.Fatal(out, err)
		}
		checkLocalCounts(t, dir, 0, 0, 0)
	}
	env = append(env, "GOCOVERDIR="+t.TempDir())
	version, err := exec.Command("go", "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for range 2 {
		out, log, err := runTestCLI(t, binary, "", env)
		if err != nil || out == last || !strings.HasSuffix(out, "版本 "+string(version)) || !regexp.MustCompile(`^tiny-claw-go 启动\n文件 demo/status.txt\n读回 status-[a-f0-9]{32}\n版本 `).MatchString(out) || strings.Count(log, "stage=Action") != 4 || strings.Contains(log, "Thinking") || strings.Count(log, "is_error=false") != 3 {
			t.Fatal(out, log, err)
		}
		last = out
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

func TestCLIWorkspacePrompt(t *testing.T) {
	bin := buildTestCLI(t)
	dir := t.TempDir()
	const input = "say \"hello\"\nnext"
	put := func(name, text string) {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("AGENTS.md", "OUT")
	put("config.local.yaml", "LLM_API_KEY: fake-key")
	const base = "You are a helpful assistant. Use available tools when needed."
	for _, lines := range []int{0, 200, 800} {
		want := base
		if lines > 0 {
			put("workspace/AGENTS.md", "IN")
			longBody := "A1 自动提交\r\n\r\n---\r\n" + strings.Repeat("    检查\r\n", lines) + "END-A"

			put("workspace/.claw/skills/a/nested/SKILL.md", "---\nname: alpha\ndescription: second\n---\nB1")
			put("workspace/.claw/skills/a-b/SKILL.md", "---\nname: zebra\ndescription: first\n---\n"+longBody)
			want += "\n\nProject rules:\nIN\n\nSkill: zebra\nDescription: first\n" + longBody + "\n\nSkill: alpha\nDescription: second\nB1"
		}
		size := len(want) + len(input)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if size > 3000 {
				t.Error("over-budget prompt reached provider")
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			var body struct {
				Messages []struct{ Role, Content string }
				Tools    []struct{ Function struct{ Name string } }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			m := body.Messages
			if len(m) != 2 || m[0].Role != "system" || m[0].Content != want || m[1].Role != "user" || m[1].Content != input {
				t.Errorf("messages: %#v", m)
			}
			if len(body.Tools) != 1 || body.Tools[0].Function.Name != "get_weather" {
				t.Errorf("tools: %#v", body.Tools)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"answer"}}]}`)
		}))
		cmd := exec.Command(bin, input)
		cmd.Dir = dir
		cmd.Env = append(cliTestEnv(), "LLM_PROTOCOL=openai", "LLM_BASE_URL="+server.URL)
		out, err := cmd.CombinedOutput()
		server.Close()
		if size > 3000 {
			msg := fmt.Sprintf("Action request byte budget exceeded (estimated=%d, limit=3000)", size)
			if err == nil || !bytes.Contains(out, []byte(msg)) {
				t.Fatalf("%v: %s", err, out)
			}
		} else if err != nil || !bytes.Contains(out, []byte("answer")) || bytes.Contains(out, []byte("tool_seq=")) {
			t.Fatalf("%v: %s", err, out)
		}
		for _, marker := range []string{"自动提交", "A1", "END-A", "B1"} {
			if bytes.Contains(out, []byte(marker)) {
				t.Errorf("skill body marker %q leaked to terminal or logs", marker)
			}
		}
		if lines == 0 {
			if _, err := os.Stat(filepath.Join(dir, "workspace")); !os.IsNotExist(err) {
				t.Fatal("missing workspace created")
			}
		}
	}
}

func checkDemoIsolation(t *testing.T, bin, mode string) string {
	t.Helper()
	dir := t.TempDir()
	for _, label := range []string{"workspace", "read-demo", "local-demo", "feishu-demo", "."} {
		path := filepath.Join(dir, label)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "AGENTS.md"), []byte("DECOY"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const marker = "PRIVATE-WORKSPACE-STON76"
	tmp := filepath.Join(dir, marker)
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Dir = dir
	cmd.Env = append(cliTestEnv(), "CLAW_LOCAL_DEMO="+mode, "TMPDIR="+tmp)
	var logs bytes.Buffer
	cmd.Stderr = &logs
	out, err := cmd.Output()
	if bytes.Contains(logs.Bytes(), []byte(marker)) || bytes.Contains(out, []byte(marker)) {
		t.Fatalf("mode %q disclosed private workspace path", mode)
	}
	if err != nil || !strings.Contains(logs.String(), `work_dir="[redacted]"`) || strings.Contains(logs.String()+string(out), "DECOY") {
		t.Fatalf("%v: %s %s", err, out, logs.String())
	}
	return string(out)
}

func TestTerminalDemoIsolation(t *testing.T) {
	bin := buildTestCLI(t)
	t.Run("default", func(t *testing.T) {
		if out := checkDemoIsolation(t, bin, ""); !demoOutput.MatchString(out) {
			t.Fatal(out)
		}
	})
	t.Run("local", func(t *testing.T) { checkDemoIsolation(t, bin, "1") })
}

func TestCLIPlanMode(t *testing.T) {
	for _, mode := range []string{"", "1"} {
		t.Run("mode="+mode, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile("config.local.yaml", []byte("LLM_API_KEY: fake"), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("LLM_PROTOCOL", "openai")
			t.Setenv("CLAW_PLAN_MODE", mode)
			files := []string{"PLAN.md", "TODO.md"}
			bodies := []string{"colors", "- [ ] generate"}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages []struct{ Content string }
					Tools    []struct{ Function struct{ Name string } }
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				names := map[string]bool{}
				for _, tool := range req.Tools {
					names[tool.Function.Name] = true
				}
				enabled := mode == "1"
				if !names["get_weather"] || strings.Contains(req.Messages[0].Content, "PLAN.md") != enabled {
					t.Error(names, req.Messages)
				}
				for _, name := range []string{"read_file", "write_file", "edit_file", "spawn_subagent"} {
					if names[name] != enabled {
						t.Error(names)
					}
				}
				i := requests
				requests++
				w.Header().Set("Content-Type", "application/json")
				if enabled && i < len(files) {
					if i == 1 && req.Messages[len(req.Messages)-1].Content != "PLAN.md" {
						t.Error("missing plan result")
					}
					args, _ := json.Marshal(map[string]string{"path": files[i], "content": bodies[i]})
					fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"create%d","type":"function","function":{"name":"write_file","arguments":%q}}]}}]}`, i, args)
					return
				}
				fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"done"}}]}`)
			}))
			t.Setenv("LLM_BASE_URL", server.URL)
			err := run(t.Context(), []string{"colors"})
			server.Close()
			if err != nil {
				t.Fatal(err)
			}
			if mode == "" {
				if _, err := os.Stat("workspace"); !os.IsNotExist(err) || requests != 1 {
					t.Fatal(err, requests)
				}
				return
			}
			if requests != 3 {
				t.Fatal(requests)
			}
			for i, name := range files {
				if got, err := os.ReadFile("workspace/" + name); err != nil || string(got) != bodies[i] {
					t.Fatal(name, string(got), err)
				}
			}
		})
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
					fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"A","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"hidden-city\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":20}}`)
				} else if tt.fail {
					http.Error(w, "hidden-failure", 400)
				} else {
					fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"answer"}}]%s}`, tt.second)
				}
			}))
			defer server.Close()
			out, logs, err := runTestCLI(t, binary, "LLM_API_KEY: hidden-key", []string{"LLM_PROTOCOL=openai", "LLM_BASE_URL=" + server.URL, "LLM_MODEL=" + tt.model}, "hidden-prompt")
			if (err != nil) != tt.fail || (!tt.fail && out != "tiny-claw-go 启动\nanswer\n") || strings.Contains(logs, "hidden-") || strings.Count(logs, "latency=") != 2 || strings.Count(logs, "会话合计") != 1 || !strings.Contains(logs, tt.status) || !strings.Contains(logs, "会话合计 "+tt.total) {
				t.Fatal(out, logs, err)
			}
		})
	}
}
