package prompt

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestBuildOrdersFullPathsAndSkipsInvalidSkills(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "AGENTS.md", "项目约定")
	for file, data := range map[string]string{
		"a/nested/SKILL.md": "---\nname: alpha\ndescription: second\n---\nsecret",
		"a-b/SKILL.md":      "---\r\nname: zebra\r\ndescription: 'first: 中文'\r\n---\r\nbody",
		"missing/SKILL.md":  "---\nname: invalid\n---\ndescription: body",
		"empty/SKILL.md":    "---\nname: '  '\ndescription: missing\n---",
		"bad/SKILL.md":      "---\nname: [\ndescription: invalid\n---",
		"open/SKILL.md":     "---\nname: test\ndescription: incomplete",
		"other.md":          "---\nname: other\ndescription: ignore\n---",
	} {
		write(t, dir, ".claw/skills/"+file, data)
	}
	want := base + "\n\nProject rules:\n项目约定\n\nSkill: zebra\nDescription: first: 中文\nbody\n\nSkill: alpha\nDescription: second\nsecret"
	if got := Build(dir); got.Role != schema.RoleSystem || got.Content != want {
		t.Fatalf("got %#v, want %q", got, want)
	}
}

func TestWorkspaceBoundary(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	write(t, parent, "AGENTS.md", "outside")
	write(t, parent, ".claw/skills/demo/SKILL.md", "---\nname: outside\ndescription: ignore\n---")
	for _, dir := range []string{"", "./workspace", t.TempDir()} {
		if got := Build(dir).Content; got != base {
			t.Fatalf("fallback for %q = %q", dir, got)
		}
	}
	for _, name := range []string{".", "AGENTS.md", ".claw", ".claw/skills", ".claw/skills/demo", ".claw/skills/demo/SKILL.md"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "workspace")
			link := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(parent, name), link); err != nil {
				t.Fatal(err)
			}
			if got := Build(dir + "/").Content; got != base {
				t.Fatalf("followed %s: %q", name, got)
			}
		})
	}
	dir := t.TempDir()
	write(t, dir, "rules", "internal")
	if err := os.Symlink("rules", filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if got := Build(dir).Content; got != base {
		t.Fatalf("followed internal link: %q", got)
	}
}

func TestInvalidSourcesLeaveWorkspaceIntact(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "agents.md", "wrong case")
	const valid = "---\nname: shared\ndescription: valid\n---\nbody"
	for name, data := range map[string]string{
		"a/SKILL.md":               valid,
		"b/SKILL.md":               strings.NewReplacer("valid", "second", "body", "other").Replace(valid),
		"duplicate/SKILL.md":       strings.Replace(valid, "name:", "name: first\nname:", 1),
		"integer/SKILL.md":         strings.Replace(valid, "shared", "123", 1),
		"list/SKILL.md":            strings.Replace(valid, "valid", "[desc]", 1),
		"case/skill.md":            valid,
		"directory/SKILL.md/other": valid,
		"unreadable/SKILL.md":      valid,
		"not-first/SKILL.md":       "\n" + valid,
		"not-end/SKILL.md":         strings.Replace(valid, "---\nbody", "--- text\nbody", 1),
	} {
		write(t, dir, ".claw/skills/"+name, data)
	}
	skills := filepath.Join(dir, ".claw/skills")
	for folder, target := range map[string]string{"internal": "../a/SKILL.md", "broken": "../missing"} {
		link := filepath.Join(skills, folder)
		if err := os.Mkdir(link, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(link, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(skills, "SKILL.md"), 0600); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(skills, "unreadable/SKILL.md")
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		state := map[string]string{}
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			state[path] = info.Mode().String()
			if info.Mode().IsRegular() && path != blocked {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				state[path] += string(data)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := snapshot()
	want := base + "\n\nSkill: shared\nDescription: valid\nbody\n\nSkill: shared\nDescription: second\nother"
	if _, err := os.ReadFile(blocked); err == nil {
		t.Log("privileged process can read mode 000")
		want += "\n\nSkill: shared\nDescription: valid\nbody"
	}
	if got := Build(dir).Content; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("workspace changed")
	}
}

func TestConcurrentSkillBodies(t *testing.T) {
	for _, marker := range []string{"left", "right"} {
		t.Run(marker, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			const header = "---\nname: shared\ndescription: steps\n---"
			const entry = "\n\nSkill: shared\nDescription: steps"
			body := "\n  " + marker + "\n---\n日本語\n\n" + strings.Repeat("    x", 2000) + "\n"
			write(t, dir, ".claw/skills/a/SKILL.md", header+"\n"+body)
			write(t, dir, ".claw/skills/b/SKILL.md", header)
			write(t, dir, ".claw/skills/c/SKILL.md", header+"\n"+marker)
			want := base + entry + "\n" + body + entry + entry + "\n" + marker
			for range 10 {
				if got := Build(dir).Content; got != want {
					t.Fatalf("wrong bodies in %s: got %d bytes, want %d", marker, len(got), len(want))
				}
			}
		})
	}
}
