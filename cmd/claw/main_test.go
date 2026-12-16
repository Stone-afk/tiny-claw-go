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
			markerCall := `tool_call_id="echo-1" name="echo" is_error=false`
			if tt.args == nil {
				markerCall = `tool_call_id="read-1" name="read_file" is_error=false`
				if !demoOutput.MatchString(stdout.String()) {
					t.Fatal("missing demo result")
				}
			} else if stdout.String() != want {
				t.Fatalf("stdout=%q want=%q", stdout.String(), want)
			}
			for _, marker := range []string{"stage=Thinking", "stage=Action", `plan="`} {
				if strings.Count(stderr.String(), marker) != 2 {
					t.Fatalf("marker=%q stderr=%q", marker, stderr.String())
				}
			}
			if strings.Count(stderr.String(), markerCall) != 1 || !strings.Contains(stderr.String(), "round=2") || !strings.Contains(stderr.String(), "task complete") {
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
				actions, thinking, executions := strings.Count(logs, "stage=Action"), strings.Count(logs, "stage=Thinking"), strings.Count(logs, `tool_call_id="weather-1"`)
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

var demoOutput = regexp.MustCompile("^tiny-claw-go 启动\nhello-[0-9a-f]{32}\n$")

func TestReadObservation(t *testing.T) {
	model := mockProvider{}
	defs := []schema.ToolDefinition{{Name: "read_file"}}
	old := schema.Message{Role: schema.RoleUser, ToolCallID: "read-1", Content: "OLD"}
	h := []schema.Message{{Role: schema.RoleUser, Content: "prompt"}, old}
	first, err := model.Generate(t.Context(), h, defs)
	if err != nil || len(first.ToolCalls) != 1 {
		t.Fatal(first, err)
	}
	call := first.ToolCalls[0]
	if call.ID != "read-1" || call.Name != "read_file" || string(call.Arguments) != `{"path":"hello.txt"}` {
		t.Fatal(call)
	}
	h = append(h, *first)
	missing := model
	if _, err := missing.Generate(t.Context(), h, defs); err == nil {
		t.Fatal("accepted stale observation")
	}
	h = append(h, schema.Message{Role: schema.RoleUser, ToolCallID: call.ID, Content: "CHANGED"}, schema.Message{Role: schema.RoleUser, ToolCallID: "other", Content: "DECOY"})
	final, err := model.Generate(t.Context(), h, defs)
	if err != nil || final.Content != "CHANGED" {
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
				path := filepath.Join(dir, "hello.txt")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatal("mode")
				}
				written = string(data)
				if seen[written] || !demoOutput.MatchString("tiny-claw-go 启动\n"+written+"\n") {
					t.Fatal("marker")
				}
				seen[written] = true
				tool, err = tools.NewReadFileTool(dir)
				return tool, err
			}
			ops.remove = func(dir string) error {
				if tool != nil {
					if _, err := tool.Execute(t.Context(), json.RawMessage(`{"path":"hello.txt"}`)); err == nil {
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
				got := r.Execute(ctx, schema.ToolCall{ID: "read-1", Name: "read_file", Arguments: json.RawMessage(`{"path":"hello.txt"}`)})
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
	binary := buildTestCLI(t)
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
						Messages []map[string]any
						Thinking struct{ Type string }
					}
					if json.Unmarshal(raw, &body) != nil || body.Thinking.Type != "disabled" {
						t.Error("invalid request")
					}
					w.Header().Set("Content-Type", "application/json")
					if requests == 1 {
						id := "G"
						if bad {
							id = ""
						}
						if protocol == "openai" {
							fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"F","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}},{"id":%q,"type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"北京\"}"}}]}}]}`, id)
						} else {
							fmt.Fprintf(w, `{"role":"assistant","content":[{"type":"tool_use","id":"F","name":"read_file","input":{"path":"hello.txt"}},{"type":"tool_use","id":%q,"name":"get_weather","input":{"city":"北京"}}]}`, id)
						}
						return
					}
					msgs := body.Messages
					last := msgs[len(msgs)-1]
					if protocol == "openai" {
						prev := msgs[len(msgs)-2]
						if prev["role"] != "tool" || last["role"] != "tool" || prev["tool_call_id"] != "F" || last["tool_call_id"] != "G" || prev["content"] != "unknown tool" || last["content"] != "北京（模拟）：晴，25°C" {
							t.Error("wrong tool messages")
						}
						fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
					} else {
						blocks := last["content"].([]any)
						if last["role"] != "user" || len(blocks) != 2 {
							t.Error("wrong grouping")
							return
						}
						for i, id := range []string{"F", "G"} {
							b := blocks[i].(map[string]any)
							if b["type"] != "tool_result" || b["tool_use_id"] != id || b["content"].([]any)[0].(map[string]any)["text"] != []string{"unknown tool", "北京（模拟）：晴，25°C"}[i] {
								t.Error("wrong observation")
							}
						}
						fmt.Fprint(w, `{"role":"assistant","content":[{"type":"text","text":"ok"}]}`)
					}
				}))
				cmd := exec.Command(binary)
				cmd.Dir = dir
				cmd.Env = append(cliTestEnv(), "LLM_PROTOCOL="+protocol, "LLM_BASE_URL="+server.URL)
				out, err := cmd.CombinedOutput()
				server.Close()
				logs := string(out)
				if strings.Contains(logs, "FORBIDDEN") || strings.Contains(logs, "fake-key") {
					t.Fatal("leak")
				}
				if bad {
					if err == nil || requests != 1 || strings.Contains(logs, "tool_call_id=") {
						t.Fatal("invalid batch dispatched")
					}
				} else if err != nil || requests != 2 || !strings.Contains(logs, `tool_call_id="F" name="read_file" is_error=true`) || !strings.Contains(logs, `tool_call_id="G" name="get_weather" is_error=false`) {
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
			if !strings.Contains(logs, `name="echo"`) || out != want {
				t.Fatal("wrong echo")
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatal("workspace retained")
		}
	}
}
