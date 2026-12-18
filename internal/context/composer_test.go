package session

import (
	"os"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/prompt"
)

func TestPlanModePrompt(t *testing.T) {
	for _, tc := range []struct{ name, plan, todo string }{
		{"empty", "缺失", "缺失"}, {"plan", "存在", "缺失"}, {"todo", "缺失", "存在"}, {"both", "存在", "存在"}, {"directory", "未知", "缺失"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(dir+"/.claw/skills/demo", 0700); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"AGENTS.md": "rules", ".claw/skills/demo/SKILL.md": "---\nname: example\ndescription: test\n---\nskill body"}
			if tc.plan == "存在" {
				files["PLAN.md"] = "private plan"
			}
			if tc.todo == "存在" {
				files["TODO.md"] = "private todo"
			}
			if tc.plan == "未知" {
				if err := os.Mkdir(dir+"/PLAN.md", 0700); err != nil {
					t.Fatal(err)
				}
			}
			for path, data := range files {
				if err := os.WriteFile(dir+"/"+path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			base := prompt.Build(dir)
			if got := BuildPrompt(dir, false); got.Content != base.Content || got.Role != base.Role || strings.Contains(got.Content, "PLAN.md") {
				t.Fatal(got)
			}
			got := BuildPrompt(dir, true)
			if !strings.HasPrefix(got.Content, base.Content) || strings.Contains(got.Content, "private") {
				t.Fatal(got)
			}
			for _, want := range []string{"rules", "skill body", "PLAN.md=" + tc.plan, "TODO.md=" + tc.todo, "先写 PLAN.md", "再写 TODO.md", "先读两份", "只补缺失", "首个未完成", "核对已有产物", "验收通过", "仅勾选", "全部完成", "读取失败", "冲突", "歧义"} {
				if !strings.Contains(got.Content, want) {
					t.Errorf("missing %q", want)
				}
			}
			for path, state := range map[string]string{"PLAN.md": tc.plan, "TODO.md": tc.todo} {
				if _, err := os.Stat(dir + "/" + path); os.IsNotExist(err) != (state == "缺失") {
					t.Fatal(path, err)
				}
			}
		})
	}
}
