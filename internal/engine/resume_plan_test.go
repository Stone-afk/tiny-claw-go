package engine

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const (
	colorPlan = "colors.md: red, green, blue, one per line\n"
	colors    = "red\ngreen\nblue\n"
	generate  = "- [ ] generate colors.md"
	check     = "- [ ] check rows"
	revised   = "- [ ] verify exactly 3 rows (user edit)"
	todo      = generate + "\n" + check + "\n"
)

func saveRecord(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(dir+"/"+name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertRecord(t *testing.T, dir, name, want string) {
	t.Helper()
	got, err := os.ReadFile(dir + "/" + name)
	if want == "" && os.IsNotExist(err) {
		return
	}
	if err != nil || string(got) != want {
		t.Fatalf("%s=%q, want %q, err=%v", name, got, want, err)
	}
}

// Each invocation starts with only the workspace and a new model. The script
// selects its next call from the startup snapshot and returned observations.
func runColors(t *testing.T, dir string, staleEdit bool, want ...string) {
	t.Helper()
	reg := &recordingRegistry{Registry: tools.NewRegistry()}
	reader, err := tools.NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	writer, err := tools.NewWriteFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	editor, err := tools.NewEditFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Close()
	reg.Register(reader)
	reg.Register(writer)
	reg.Register(editor)

	var ids []string
	seen := map[string]string{}
	model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
		if len(ids) == 0 {
			if len(h) != 2 || h[1].Content != "colors" || h[0].Role != schema.RoleSystem {
				t.Fatal("unexpected initial history", h)
			}
		} else {
			last := h[len(h)-1]
			id := ids[len(ids)-1]
			result := reg.results[len(ids)-1]
			if last.ToolCallID != id || result.ToolCallID != id || (!result.IsError && last.Content != result.Output) || last.Role != schema.RoleUser {
				t.Fatal(last, result)
			}
			if result.IsError && (!staleEdit || id != "mark" || result.Output != "请重新读取文件" || !strings.HasPrefix(last.Content, result.Output+guide) || !strings.Contains(last.Content, "read_file")) {
				t.Fatal(result)
			}
			seen[id] = last.Content
		}
		call := func(id, name, path string, fields ...string) (*schema.Message, error) {
			args := map[string]string{"path": path}
			for i := 0; i < len(fields); i += 2 {
				args[fields[i]] = fields[i+1]
			}
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
			return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: id, Name: name, Arguments: raw}}}, nil
		}
		done := func(text string) (*schema.Message, error) { m := assistant(text); return &m, nil }
		if _, ok := seen["mark"]; ok {
			if seen["retry-read"] != "" {
				return done("edit failed")
			}
			if staleEdit && seen["retry-read"] == "" {
				return call("retry-read", "read_file", "TODO.md")
			}
			return done("verified")
		}
		sys := h[0].Content
		planMissing := strings.Contains(sys, "PLAN.md=缺失")
		todoMissing := strings.Contains(sys, "TODO.md=缺失")
		if !planMissing && seen["plan"] == "" {
			return call("plan", "read_file", "PLAN.md")
		}
		if !todoMissing && seen["todo"] == "" {
			return call("todo", "read_file", "TODO.md")
		}
		if planMissing && todoMissing {
			if seen["create-plan"] == "" {
				return call("create-plan", "write_file", "PLAN.md", "content", colorPlan)
			}
			if seen["create-todo"] == "" {
				return call("create-todo", "write_file", "TODO.md", "content", todo)
			}
			if seen["generate"] == "" {
				return call("generate", "write_file", "colors.md", "content", colors)
			}
		} else if (!planMissing && seen["plan"] != colorPlan) || (!todoMissing && !strings.Contains(seen["todo"], "colors.md")) {
			return done("ambiguous")
		}
		if seen["table"] == "" {
			return call("table", "read_file", "colors.md")
		}
		if seen["table"] != colors {
			return done("wrong table")
		}
		if planMissing != todoMissing {
			if seen["repair"] != "" {
				return done("repaired")
			}
			if planMissing {
				return call("repair", "write_file", "PLAN.md", "content", colorPlan)
			}
			return call("repair", "write_file", "TODO.md", "content", todo)
		}
		item := generate
		if !todoMissing && !strings.Contains(seen["todo"], generate) {
			if !strings.Contains(seen["todo"], revised) || strings.Count(seen["table"], "\n") != 3 {
				return done("no matching step")
			}
			item = revised
		}
		if staleEdit {
			item += " stale"
		}
		return call("mark", "edit_file", "TODO.md", "old_text", item, "new_text", strings.Replace(item, "[ ]", "[x]", 1))
	})
	s := fresh(dir)
	reporter := &traceReporter{}
	if err := NewAgentEngine(model, reg, dir, false, true).Handle(t.Context(), s, "colors", reporter); err != nil {
		t.Fatal(err)
	}
	t.Logf("tool IDs: %v", ids)
	if !slices.Equal(ids, want) || len(reg.results) != len(ids) {
		t.Fatalf("calls %v want %v", ids, want)
	}
	if staleEdit && (!slices.Contains(reporter.events, "edit_file:true:请重新读取文件") || seen["retry-read"] != todo) {
		t.Fatal(reporter.events, seen)
	}
}

func TestResumePlan(t *testing.T) {
	t.Run("restart", func(t *testing.T) {
		dir := t.TempDir()
		runColors(t, dir, false, "create-plan", "create-todo", "generate", "table", "mark")
		first := strings.Replace(todo, "[ ]", "[x]", 1)
		assertRecord(t, dir, "PLAN.md", colorPlan)
		assertRecord(t, dir, "TODO.md", first)
		assertRecord(t, dir, "colors.md", colors)
		edited := strings.Replace(first, check, revised, 1)
		saveRecord(t, dir, "TODO.md", edited)
		runColors(t, dir, false, "plan", "todo", "table", "mark")
		assertRecord(t, dir, "PLAN.md", colorPlan)
		assertRecord(t, dir, "TODO.md", strings.Replace(edited, "[ ]", "[x]", 1))
		assertRecord(t, dir, "colors.md", colors)
	})
	for _, tc := range []struct {
		name, plan, list, table, wantPlan, wantList string
		calls                                       []string
	}{
		{"written", colorPlan, todo, colors, colorPlan, strings.Replace(todo, "[ ]", "[x]", 1), []string{"plan", "todo", "table", "mark"}},
		{"mismatch", colorPlan, todo, "red\n", colorPlan, todo, []string{"plan", "todo", "table"}},
		{"planOnly", colorPlan, "", colors, colorPlan, todo, []string{"plan", "table", "repair"}},
		{"todoOnly", "", todo, colors, colorPlan, todo, []string{"todo", "table", "repair"}},
		{"ambiguous", "?", "", colors, "?", "", []string{"plan"}},
		{"failedEdit", colorPlan, todo, colors, colorPlan, todo, []string{"plan", "todo", "table", "mark", "retry-read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{"PLAN.md": tc.plan, "TODO.md": tc.list, "colors.md": tc.table} {
				if body != "" {
					saveRecord(t, dir, name, body)
				}
			}
			runColors(t, dir, tc.name == "failedEdit", tc.calls...)
			assertRecord(t, dir, "PLAN.md", tc.wantPlan)
			assertRecord(t, dir, "TODO.md", tc.wantList)
			assertRecord(t, dir, "colors.md", tc.table)
		})
	}
}
