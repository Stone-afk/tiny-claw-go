package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
	"go.yaml.in/yaml/v3"
)

var samples = [...]string{"a.txt", "b.txt", "c.txt"}

type mockProvider struct {
	actions int
	calls   []schema.ToolCall
}

func (m *mockProvider) Generate(_ context.Context, history []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
	reply := &schema.Message{Role: schema.RoleAssistant}
	if len(defs) == 0 {
		reply.Content = "使用工具获取结果"
		if m.actions > 0 {
			reply.Content = "根据工具结果回答"
		}
		return reply, nil
	}
	m.actions++
	if m.actions == 1 {

		if defs[0].Name == "read_file" {
			for i, path := range samples {
				args, err := json.Marshal(map[string]string{"path": path})
				if err != nil {
					return nil, err
				}
				m.calls = append(m.calls, schema.ToolCall{ID: fmt.Sprintf("read-%d", i+1), Name: "read_file", Arguments: args})
			}
		} else {
			for i := len(history) - 1; i >= 0; i-- {
				msg := history[i]
				if msg.Role == schema.RoleUser && msg.ToolCallID == "" {
					args, err := json.Marshal(map[string]string{"text": msg.Content})
					if err != nil {
						return nil, err
					}
					m.calls = []schema.ToolCall{{ID: "echo-1", Name: "echo", Arguments: args}}
					break
				}
			}
			if len(m.calls) == 0 {
				return nil, errors.New("mock provider requires a user message")
			}
		}
		reply.ToolCalls = m.calls
		return reply, nil
	}
	// Ignore observations from before this action, even if the ID is reused.
	start := len(history) - 1
	for start >= 0 && len(history[start].ToolCalls) == 0 {
		start--
	}
	if start < 0 {
		return nil, errors.New("missing tool action")
	}
	action := history[start]
	if action.Role != schema.RoleAssistant || len(action.ToolCalls) != len(m.calls) {
		return nil, errors.New("missing tool action")
	}
	var outputs []string
	for i, call := range m.calls {
		if action.ToolCalls[i].ID != call.ID || action.ToolCalls[i].Name != call.Name {
			return nil, errors.New("unexpected tool action")
		}
		pos := start + 1 + i
		if pos >= len(history) || history[pos].Role != schema.RoleUser || history[pos].ToolCallID != call.ID {
			return nil, errors.New("missing tool observation")
		}
		outputs = append(outputs, history[pos].Content)
	}
	reply.Content = strings.Join(outputs, "\n")
	return reply, nil
}

func stringArgument(raw json.RawMessage, key string) (string, error) {
	var args map[string]json.RawMessage
	var value *string
	if json.Unmarshal(raw, &args) != nil || json.Unmarshal(args[key], &value) != nil || value == nil {
		return "", fmt.Errorf("expected string %s", key)
	}
	return *value, nil
}

func stringSchema(key string) map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{key: map[string]any{"type": "string"}}, "required": []string{key}}
}

type echoTool struct{}

func (echoTool) Name() string { return "echo" }

func (e echoTool) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: e.Name(), Description: "返回输入的文本", InputSchema: stringSchema("text")}
}

func (echoTool) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	return stringArgument(raw, "text")
}

type weatherTool struct{}

func (weatherTool) Name() string { return "get_weather" }

func (w weatherTool) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: w.Name(), Description: "返回城市的模拟天气", InputSchema: stringSchema("city")}
}

func (weatherTool) Execute(_ context.Context, raw json.RawMessage) (string, error) {
	city, err := stringArgument(raw, "city")
	if err != nil || strings.TrimSpace(city) == "" {
		return "", fmt.Errorf("missing city")
	}
	return city + "（模拟）：晴，25°C", nil
}

type llmConfig struct{ protocol, apiKey, baseURL, model string }

func loadLLMConfig() (llmConfig, error) {
	config := llmConfig{protocol: os.Getenv("LLM_PROTOCOL")}
	if config.protocol == "" {
		return config, nil
	}
	if config.protocol != "openai" && config.protocol != "anthropic" {
		return config, fmt.Errorf("LLM_PROTOCOL must be openai or anthropic")
	}
	const filename = "config.local.yaml"
	data, err := os.ReadFile(filename)
	if err != nil {
		return config, fmt.Errorf("read %s: %w", filename, err)
	}
	var local struct {
		APIKey string `yaml:"LLM_API_KEY"`
	}
	if err := yaml.Unmarshal(data, &local); err != nil {
		// YAML parser errors may include the secret value.
		return config, fmt.Errorf("invalid YAML in %s", filename)
	}
	config.apiKey = strings.TrimSpace(local.APIKey)
	if config.apiKey == "" {
		return config, fmt.Errorf("LLM_API_KEY is required in %s", filename)
	}
	config.baseURL = os.Getenv("LLM_BASE_URL")
	if config.baseURL == "" {
		config.baseURL = "https://api.deepseek.com"
		if config.protocol == "anthropic" {
			config.baseURL += "/anthropic"
		}
	}
	config.model = os.Getenv("LLM_MODEL")
	if config.model == "" {
		config.model = "deepseek-flash"
	}
	return config, nil
}

// Keep filesystem operations local to one run so failures can be exercised
// without changing process-wide state.
type demoFS struct {
	closeRoot func(io.Closer) error
	mkdir     func() (string, error)
	create    func(string) (io.WriteCloser, error)
	open      func(string) (*tools.ReadFileTool, error)
	remove    func(string) error
}

func demoFiles() demoFS {
	return demoFS{
		closeRoot: io.Closer.Close,
		mkdir:     func() (string, error) { return os.MkdirTemp("", "tiny-claw-") },
		create: func(path string) (io.WriteCloser, error) {
			return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		},
		open:   tools.NewReadFileTool,
		remove: os.RemoveAll,
	}
}

func withDemo(fs demoFS, run func(string, tools.Registry) error) (err error) {
	dir, err := fs.mkdir()
	if err != nil {
		return errors.New("cannot create demo workspace")
	}
	defer func() {
		if fs.remove(dir) != nil {
			err = errors.Join(err, errors.New("cannot remove demo workspace"))
		}
	}()
	for _, path := range samples {
		f, err := fs.create(filepath.Join(dir, path))
		if err != nil {
			return errors.New("cannot create sample")
		}
		var marker [16]byte
		rand.Read(marker[:])
		_, writeErr := fmt.Fprintf(f, "%s-%x", path, marker)
		if closeErr := f.Close(); writeErr != nil || closeErr != nil {
			return errors.New("cannot save sample")
		}
	}
	reader, err := fs.open(dir)
	if err != nil {
		return errors.New("cannot open demo workspace")
	}
	defer func() {
		if reader.Close() != nil {
			err = errors.Join(err, errors.New("cannot close demo workspace"))
		}
	}()
	registry := tools.NewRegistry()
	registry.Register(reader)
	return run(dir, registry)
}

func run(ctx context.Context, args []string) (err error) {
	config, err := loadLLMConfig()
	if err != nil {
		return err
	}
	if config.protocol == "" && len(args) == 0 {
		if os.Getenv("CLAW_LOCAL_DEMO") == "feishu" {
			return runFeishuDemo(ctx, os.Stdout)
		}
		if os.Getenv("CLAW_LOCAL_DEMO") == "edit" {
			return runEdit(ctx, demoFiles(), tools.NewRegistry(), os.Stdout)
		}
		if os.Getenv("CLAW_LOCAL_DEMO") == "1" {
			return runLocal(ctx, demoFiles(), versionOnly, os.Stdout)
		}
		return withDemo(demoFiles(), func(dir string, r tools.Registry) error {
			return runTerminal(ctx, terminalSession(dir), engine.NewAgentEngine(&mockProvider{}, r, dir, true, false), "一次读取 a.txt、b.txt、c.txt 并按序返回内容")
		})
	}
	_, err = os.Getwd()
	if err != nil {
		return errors.New("cannot locate working directory")
	}
	input := strings.Join(args, " ")
	registry := tools.NewRegistry()
	var model provider.LLMProvider
	switch config.protocol {
	case "":
		registry.Register(echoTool{})
		model = &mockProvider{}
	case "openai":
		model = provider.NewOpenAIProvider(config.apiKey, config.baseURL, config.model)
	case "anthropic":
		model = provider.NewAnthropicProvider(config.apiKey, config.baseURL, config.model)
	}
	if config.protocol != "" {
		registry.Register(weatherTool{})
		if len(args) == 0 {
			input = "北京今天天气怎么样，适合跑步吗？"
		}
	}
	const dir = "./workspace"
	s := terminalSession(dir)
	tracker := observability.NewCostTracker(model, config.model, s)
	defer reportTotals(s, tracker)
	planMode := config.protocol != "" && os.Getenv("CLAW_PLAN_MODE") == "1"
	if planMode {
		if mkdirErr := os.Mkdir(dir, 0700); mkdirErr != nil && !os.IsExist(mkdirErr) {
			return errors.New("cannot create workspace")
		}
		if info, statErr := os.Lstat(dir); statErr != nil || !info.IsDir() {
			return errors.New("invalid workspace")
		}
		return withPlanEngine(dir, tracker, registry, func(agent *engine.AgentEngine) error {
			return runTerminal(ctx, s, agent, input)
		})

	}
	return runTerminal(ctx, s, engine.NewAgentEngine(tracker, registry, dir, config.protocol == "", planMode), input)
}

// withPlanEngine owns both registries' file handles for this terminal run.
func withPlanEngine(dir string, model provider.LLMProvider, registry tools.Registry, runAgent func(*engine.AgentEngine) error) (err error) {
	reader, openErr := tools.NewReadFileTool(dir)
	if openErr != nil {
		return openErr
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	writer, openErr := tools.NewWriteFileTool(dir)
	if openErr != nil {
		return openErr
	}
	defer func() { err = errors.Join(err, writer.Close()) }()
	editor, openErr := tools.NewEditFileTool(dir)
	if openErr != nil {
		return openErr
	}
	defer func() { err = errors.Join(err, editor.Close()) }()
	registry.Register(reader)
	registry.Register(writer)
	registry.Register(editor)
	childReader, err := tools.NewReadFileTool(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, childReader.Close()) }()
	child := tools.NewRegistry()
	child.Register(childReader)
	child.Use(func(_ context.Context, call schema.ToolCall) (bool, string) {
		return call.Name == "read_file", "read-only subagent"
	})
	agent := engine.NewAgentEngine(model, registry, dir, false, true)
	registry.Register(tools.NewSubagentTool(agent, child, &terminalReporter{}))
	return runAgent(agent)
}

func main() {
	fmt.Println("tiny-claw-go 启动")
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const statusPath = "demo/status.txt"

var releaseLine = regexp.MustCompile(`\Ago version go[0-9]+\.[0-9]+(\.[0-9]+)? [a-z0-9]+/[a-z0-9]+\n\z`)
var invalidTurn = errors.New("演示步骤核对失败")

func versionOnly(ctx context.Context, dir, command string, w io.Writer) error {
	if command != "go version" {
		return &tools.BashError{Kind: "input"}
	}
	return tools.RunLocalBash(ctx, dir, command, w)
}

// The session is both the scripted provider and the gate in front of its
// private registry. Only one approved request may be outstanding.
type localSession struct {
	tools.Registry
	requests    [3]schema.ToolCall
	observed    [3]string
	marker      string
	step, start int
	pending     bool
	result      *schema.ToolResult
	failure     error
	cleanup     func() error
	done        bool
}

func newSession(marker string, cleanup func() error) *localSession {
	args, _ := json.Marshal(map[string]string{"path": statusPath, "content": marker})
	return &localSession{Registry: tools.NewRegistry(), marker: marker, cleanup: cleanup, requests: [3]schema.ToolCall{
		{ID: "W", Name: "write_file", Arguments: args},
		{ID: "R", Name: "read_file", Arguments: json.RawMessage(`{"path":"demo/status.txt"}`)},
		{ID: "V", Name: "bash", Arguments: json.RawMessage(`{"command":"go version"}`)},
	}}
}

func (d *localSession) script() *schema.Message {
	reply := &schema.Message{Role: schema.RoleAssistant}
	if d.step < len(d.requests) {
		call := d.requests[d.step]
		call.Arguments = bytes.Clone(call.Arguments)
		reply.ToolCalls = []schema.ToolCall{call}
	}
	return reply
}

func (d *localSession) matches(call schema.ToolCall) bool {
	if d.step >= len(d.requests) {
		return false
	}
	want := d.requests[d.step]
	return call.ID == want.ID && call.Name == want.Name && bytes.Equal(call.Arguments, want.Arguments)
}
func (d *localSession) approve(reply *schema.Message, start int) error {
	if d.pending || d.done || reply == nil || reply.Role != schema.RoleAssistant || reply.Content != "" || reply.ToolCallID != "" {
		return invalidTurn
	}
	if d.step == len(d.requests) {
		if len(reply.ToolCalls) != 0 {
			return invalidTurn
		}
		if err := d.cleanup(); err != nil {
			return err
		}
		d.done = true
		return nil
	}
	if len(reply.ToolCalls) != 1 || !d.matches(reply.ToolCalls[0]) {
		return invalidTurn
	}
	d.start, d.pending = start, true
	return nil
}

func (d *localSession) Execute(ctx context.Context, call schema.ToolCall) schema.ToolResult {
	if !d.pending || d.result != nil || !d.matches(call) || ctx.Err() != nil || d.failure != nil {
		d.failure = invalidTurn
		return schema.ToolResult{ToolCallID: call.ID, IsError: true, Output: "tool execution failed"}
	}
	// Reserve the slot before dispatch, including during synchronous callbacks.
	d.result = &schema.ToolResult{}
	*d.result = d.Registry.Execute(ctx, call)
	return *d.result
}

func (d *localSession) Generate(ctx context.Context, h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.failure != nil {
		return nil, d.failure
	}
	if d.pending {
		r := d.result
		if r == nil || r.IsError || len(h) != d.start+2 {
			return nil, invalidTurn
		}
		action, obs := h[d.start], h[d.start+1]
		if action.Role != schema.RoleAssistant || action.Content != "" || action.ToolCallID != "" || len(action.ToolCalls) != 1 || !d.matches(action.ToolCalls[0]) ||
			obs.Role != schema.RoleUser || len(obs.ToolCalls) != 0 || obs.ToolCallID != d.requests[d.step].ID || r.ToolCallID != obs.ToolCallID || obs.Content != r.Output {
			return nil, invalidTurn
		}
		d.observed[d.step] = obs.Content
		d.step++
		d.pending, d.result = false, nil
	}
	reply := d.script()
	if err := d.approve(reply, len(h)); err != nil {
		return nil, err
	}
	return reply, nil
}

// Validate the actual tool output before the registry exposes any text.
type checkedTool struct {
	tools.BaseTool
	session *localSession
}

func (t checkedTool) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var out string
	var err error
	var truncated bool
	if bash, ok := t.BaseTool.(*tools.BashTool); ok {
		out, truncated, err = bash.ExecutePreview(ctx, raw)
		if err != nil || truncated || len(out) > 128 || !releaseLine.MatchString(out) {
			reason := "版本输出无效"
			var be *tools.BashError
			if errors.As(err, &be) {
				switch be.Kind {
				case "input":
					reason = "命令参数无效"
				case "workspace":
					reason = "目录无效"
				case "start":
					reason = "无法启动"
				case "exit":
					reason = "非零退出"
				case "wait":
					reason = "进程收尾失败"
				case "timeout":
					reason = "超时"
				case "canceled":
					reason = "已取消"
				}
			}
			if truncated {
				reason += " [已截断]"
			}
			t.session.failure = fmt.Errorf("查询版本失败（%s）", reason)
		}
	} else {
		out, err = t.BaseTool.Execute(ctx, raw)
		if t.Name() == "write_file" {
			if err != nil || out != statusPath {
				t.session.failure = errors.New("写入失败")
			}
		} else if err != nil || out != t.session.marker {
			t.session.failure = errors.New("读回核对失败")
		}
	}
	if t.session.failure != nil {
		return "", t.session.failure
	}
	return out, nil
}

func runLocal(ctx context.Context, fs demoFS, runner tools.BashRunner, dst io.Writer) (err error) {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	dir, err := fs.mkdir()
	if err != nil {
		return errors.New("创建演示目录失败")
	}
	var reader *tools.ReadFileTool
	var writer *tools.WriteFileTool
	cleanup := sync.OnceValue(func() error {
		var failure error
		if reader != nil && fs.closeRoot(reader) != nil {
			failure = errors.New("关闭读目录失败")
		}
		if writer != nil && fs.closeRoot(writer) != nil {
			failure = errors.Join(failure, errors.New("关闭写目录失败"))
		}
		if fs.remove(dir) != nil {
			failure = errors.Join(failure, errors.New("删除演示目录失败"))
		}
		return failure
	})
	defer func() {
		if e := cleanup(); e != nil && !errors.Is(err, e) {
			err = errors.Join(err, e)
		}
	}()
	writer, err = tools.NewWriteFileTool(dir)
	if err != nil {
		return errors.New("打开写目录失败")
	}
	reader, err = fs.open(dir)
	if err != nil {
		return errors.New("打开读目录失败")
	}
	bash, err := tools.NewBashToolWithRunner(dir, runner)
	if err != nil {
		return errors.New("初始化版本查询失败")
	}
	var seed [16]byte
	rand.Read(seed[:])
	d := newSession(fmt.Sprintf("status-%x", seed), cleanup)
	for _, tool := range []tools.BaseTool{reader, writer, bash} {
		d.Register(checkedTool{tool, d})
	}
	var sessions session.SessionManager
	if err := engine.NewAgentEngine(d, d, dir, false, false).Handle(ctx, sessions.GetOrCreate("local", dir), "写入、读回并查询 Go 版本", nil); err != nil {
		// Cancellation can stop the loop before Generate reports the safe diagnostic.
		if ctx.Err() != nil && d.failure != nil {
			return errors.Join(d.failure, ctx.Err())
		}
		return err
	}
	if !d.done {
		return invalidTurn
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	answer := fmt.Sprintf("文件 %s\n读回 %s\n版本 %s", d.observed[0], d.observed[1], d.observed[2])
	if n, err := io.WriteString(dst, answer); err != nil || n != len(answer) {
		return errors.Join(errors.New("输出演示结果失败"), ctx.Err())
	}
	return ctx.Err()
}
