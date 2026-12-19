package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const pending = "- [ ] verify 1000 without races"
const complete = "- [x] verify 1000 without races"
const plan = "Diagnose shared writes, synchronize, verify count and race detector."

type step struct {
	name string
	args map[string]string
	want string
}

func fileRead(path, want string) step {
	return step{"read_file", map[string]string{"path": path}, want}
}
func fileWrite(path, body string) step {
	return step{"write_file", map[string]string{"path": path, "content": body}, path}
}
func edit(path, old, new string) step {
	return step{"edit_file", map[string]string{"path": path, "old_text": old, "new_text": new}, path}
}
func command(cmd, want string) step { return step{"bash", map[string]string{"command": cmd}, want} }

func traces(t *testing.T, dir string) map[string]bool {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, ".claw", "traces", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, p := range paths {
		files[p] = true
	}
	return files
}

func checkSpan(t *testing.T, s *observability.Span, name, status string) {
	t.Helper()
	if s.Name != name || s.Attributes["status"] != status || s.StartTime.IsZero() || s.EndTime.Before(s.StartTime) {
		t.Fatalf("invalid %s %s: %s %v", name, status, s.Name, s.Attributes)
	}
	for _, c := range s.Children {
		if c.StartTime.Before(s.StartTime) || c.EndTime.After(s.EndTime) {
			t.Fatal("child outside parent")
		}
	}
}

func checkTrace(t *testing.T, dir, id string, before map[string]bool, steps []step, failed bool) {
	t.Helper()
	files := traces(t, dir)
	for p := range before {
		if !files[p] {
			t.Fatal("lost trace")
		}
		delete(files, p)
	}
	if len(files) != 1 {
		t.Fatal("expected one trace", files)
	}
	var root observability.Span
	for p := range files {
		raw, err := os.ReadFile(p)
		if err != nil || json.Unmarshal(raw, &root) != nil || bytes.Contains(raw, []byte(dir)) || bytes.Contains(raw, []byte("WARNING: DATA RACE")) {
			t.Fatal("invalid trace", err)
		}
	}
	status := "ok"
	if failed {
		status = "error"
	}
	checkSpan(t, &root, "Agent.Run", status)
	if root.Attributes["session_tag"] != observability.IDTag(id) || len(root.Children) != len(steps)+1 {
		t.Fatal(root.Attributes, len(root.Children))
	}
	for i, turn := range root.Children {
		state := "ok"
		count := 2
		if i == len(steps) {
			state = status
			count = 1
		}
		checkSpan(t, turn, fmt.Sprintf("Turn-%d", i+1), state)
		if len(turn.Children) != count {
			t.Fatal(turn.Name, len(turn.Children))
		}
		checkSpan(t, turn.Children[0], "LLM.Action", state)
		if count == 2 {
			tool := turn.Children[1]
			if steps[i].want == "bash: exit" {
				state = "error"
			}
			checkSpan(t, tool, "Tool.Execute", state)
			if tool.Attributes["tool_name"] != steps[i].name || tool.Attributes["call_id"] != observability.IDTag(fmt.Sprint(i)) || tool.StartTime.Before(turn.Children[0].EndTime) {
				t.Fatal(tool.Attributes)
			}
		}
	}
}

// Each decision consumes the preceding receipt. The fixture keeps the raw
// diagnostics private because the registry redacts failed command output.
func exercise(t *testing.T, f *fixture, steps []step, answer string) {
	t.Helper()
	before := traces(t, f.dir)
	calls := 0
	model := delegationScript(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		i := calls
		calls++
		if len(defs) != 4 || i > len(steps) {
			t.Fatal("unexpected action", i)
		}
		if i == 0 {
			snapshot := "PLAN.md=缺失，TODO.md=缺失"
			if steps[0].args["path"] == "PLAN.md" {
				snapshot = "PLAN.md=存在，TODO.md=存在"
			}
			if len(h) != 2 || !strings.Contains(h[0].Content, snapshot) || h[1].Content != "检查并发问题并验证" {
				t.Fatal("bad initial state", h)
			}
		} else {
			last := h[len(h)-1]
			prev := steps[i-1]
			if prev.want == "exit=0" && strings.HasPrefix(last.Content, "bash: exit") && last.ToolCallID == fmt.Sprint(i-1) {
				steps = steps[:i]
				steps[i-1].want = "bash: exit"
				return nil, errors.New("verification failed")
			}
			if last.Role != schema.RoleUser || last.ToolCallID != fmt.Sprint(i-1) || !strings.HasPrefix(last.Content, prev.want) {
				return nil, fmt.Errorf("step %d unexpected observation %q", i, last.Content)
			}
			if prev.args["command"] == raceCommand {
				result := f.runs[len(f.runs)-1]
				race := strings.Contains(result.output, "WARNING: DATA RACE")
				t.Logf("run=%d exit=%d WARNING: DATA RACE=%t", len(f.runs), result.code, race)
				if prev.want == "bash: exit" {
					if result.code <= 0 || !race {
						return nil, errors.New("missing race evidence")
					}
				} else if result.code != 0 || race || !strings.Contains(result.output, "ok") {
					return nil, errors.New("verification failed")
				}
			}
		}
		reply := &schema.Message{Role: schema.RoleAssistant, Usage: schema.NewUsage(100, 20)}
		if i == len(steps) {
			if answer == "" {
				return nil, errors.New("model interrupted")
			}
			reply.Content = answer
		} else {
			next := steps[i]
			raw, err := json.Marshal(next.args)
			if err != nil {
				t.Fatal(err)
			}
			reply.ToolCalls = []schema.ToolCall{{ID: fmt.Sprint(i), Name: next.name, Arguments: raw}}
		}
		return reply, nil
	})
	var out, logs bytes.Buffer
	d := dependencies{ctx: t.Context(), out: &out, diagnostics: &logs, model: func() (string, func() provider.LLMProvider, error) {
		return "deepseek-flash", func() provider.LLMProvider { return model }, nil
	}, command: func(dir string) (tools.BaseTool, error) {
		want, err := filepath.EvalSymlinks(f.dir)
		if err != nil || dir != want {
			t.Fatal(dir, err)
		}
		return f, nil
	}}
	err := run([]string{"-dir", f.dir, "-session", "lesson21", "-prompt", "检查并发问题并验证"}, d)
	failed := answer == ""
	if (err != nil) != failed || calls != len(steps)+1 || strings.TrimSpace(out.String()) != answer {
		t.Fatal(err, calls, out.String(), logs.String())
	}
	paid := calls
	if failed {
		paid--
	}
	bill := fmt.Sprintf("本进程会话合计 input=%d output=%d CNY=%.7f", 100*paid, 20*paid, float64(paid)*120*0.15/1e6)
	if !strings.Contains(logs.String(), bill) {
		t.Fatal(logs.String())
	}
	t.Log(bill)
	checkTrace(t, f.dir, "lesson21", before, steps, failed)
}

func fixedSource() string {
	fixed := strings.Replace(broken, "n := 0", "var mu sync.Mutex\n n := 0", 1)
	fixed = strings.Replace(fixed, "n++", "mu.Lock()\n   n++\n   mu.Unlock()", 1)
	return fixed
}
func TestCLICounterRepair(t *testing.T) {
	f := newFixture(t)
	fixed := fixedSource()
	exercise(t, f, []step{
		command("ls", "count.go\ncount_test.go\ngo.mod"), fileRead("count.go", broken),
		fileWrite("PLAN.md", plan), fileWrite("TODO.md", pending),
		command(raceCommand, "bash: exit"), edit("count.go", broken, fixed),
		command(raceCommand, "exit=0"), edit("TODO.md", pending, complete),
	}, "共享递增缺少同步。Mutex 修复后计数为 1000，竞态检测通过。")
	if len(f.runs) != 2 || read(t, f.dir, "count.go") != fixed || read(t, f.dir, "count_test.go") != assertion || read(t, f.dir, "go.mod") != module || read(t, f.dir, "PLAN.md") != plan || read(t, f.dir, "TODO.md") != complete {
		t.Fatal("unexpected project state")
	}
	t.Logf("count=1000 validated by original assertion, %s", f.runs[1].output)
}
