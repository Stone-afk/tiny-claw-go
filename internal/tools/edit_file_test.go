package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func editArgs(path, old, replacement string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"path": path, "old_text": old, "new_text": replacement})
	return raw
}

func editor(t *testing.T, dir string) *EditFileTool {
	t.Helper()
	e, err := NewEditFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	})
	return e
}

func checkDisk(t *testing.T, path, want string, mode os.FileMode) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("disk %q, want %q, err %v", got, want, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode() != mode {
		t.Fatalf("mode mismatch %v %v", info, err)
	}
}

func TestEditMatches(t *testing.T) {
	for _, tc := range []struct {
		name, original, old, replacement, want string
		failure                                error
	}{
		{"L1", "甲A=1乙", "A=1", "A=2", "甲A=2乙", nil},
		{"L1 priority", "A\r\nB + A\nB", "A\nB", "X", "A\r\nB + X", nil},
		{"L2", "甲\r\nX\r\nY\r\n乙", "X\nY", "Z", "甲\r\nZ\r\n乙", nil},
		{"L2 reverse", "X\nY\n", "X\r\nY", "Z", "Z\n", nil},
		{"L3", "甲:key=7;乙", "  key=7\t", "key=8", "甲:key=8;乙", nil},
		{"L3 normalized", "甲:X\r\nY;乙", " X\nY ", "Z", "甲:Z;乙", nil},
		{"L4 ports", "[web]\r\n    port = 8080\r\n[admin]\r\n    port = 8080\r\n", "[web]\nport = 8080", "[web]\r\n    port = 8081", "[web]\r\n    port = 8081\r\n[admin]\r\n    port = 8080\r\n", nil},
		{"L4 middle", "甲\r\nA\n  B\r\nC\n乙", "A\nB\nC", "Z", "甲\r\nZ\n乙", nil},
		{"L4 end", "  A \r\n B\n\nC \r\n乙", "A\nB\n\nC\n", "Z\n", "Z\n乙", nil},
		{"L4 EOF", " A\n B", "A\nB", "Z", "Z", nil},
		{"delete", "甲x乙", "x", "", "甲乙", nil},
		{"L1 overlap", "aaa", "aa", "x", "", errAmbiguous},
		{"L2 overlap", "a\r\na\r\na", "a\na", "x", "", errAmbiguous},
		{"L3 overlap", "aaa", " aa ", "x", "", errAmbiguous},
		{"L4 overlap", "a\n a\n a", "a\na", "x", "", errAmbiguous},
		{"late duplicate", "x" + strings.Repeat(" ", 8100) + "x", "x", "y", "", errAmbiguous},
		{"blank", "a", " \t", "x", "", errEdit},
		{"operator", "a == b", "a != b", "x", "", errNoMatch},
		{"space", "a b", "a  b", "x", "", errNoMatch},
		{"bare CR", "a\rb", "a\nb", "x", "", errNoMatch},
		{"L4 needs newline", " A\n B", "A\nB\n", "x", "", errNoMatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := fuzzyReplace(tc.original, tc.old, tc.replacement)
			if err != tc.failure || err == nil && got != tc.want {
				t.Fatalf("got %q %v", got, err)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "file")
			if err := os.WriteFile(path, []byte(tc.original), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0640); err != nil {
				t.Fatal(err)
			}
			out, err := editor(t, dir).Execute(t.Context(), editArgs("file", tc.old, tc.replacement))
			if err != tc.failure || err == nil && out != "file" {
				t.Fatalf("result %q %v", out, err)
			}
			want := tc.want
			if err != nil {
				want = tc.original
			}
			checkDisk(t, path, want, 0640)
		})
	}
}

func TestEditRegistry(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "x")
	if err := os.WriteFile(name, []byte("aab"), 0600); err != nil {
		t.Fatal(err)
	}
	e := editor(t, dir)
	e.Definition().InputSchema.(map[string]any)["required"].([]string)[0] = "changed"
	if strings.Join(e.Definition().InputSchema.(map[string]any)["required"].([]string), ",") != "path,old_text,new_text" {
		t.Fatal("shared or incorrect schema")
	}
	r := NewRegistry()
	r.Register(e)
	check := func(raw, output string, fail bool) {
		t.Helper()
		got := r.Execute(t.Context(), schema.ToolCall{ID: "edit-id", Name: "edit_file", Arguments: json.RawMessage(raw)})
		if got != (schema.ToolResult{ToolCallID: "edit-id", IsError: fail, Output: output}) {
			t.Fatalf("%q: %+v", raw, got)
		}
		if fail {
			checkDisk(t, name, "aab", 0600)
		}
	}
	for _, raw := range []string{
		"{", "[]", "{}", "null",
		`{"path":"x","old_text":"b"}`,
		`{"path":"x","old_text":"b","new_text":null}`,
		`{"path":"x","old_text":"b","new_text":1}`,
		`{"path":"x","old_text":"b","new_text":"","extra":""}`,
		`{"path":"x","old_text":"b","new_text":"","new_text":""}`,
		`{"path":"x","old_text":"b","new_text":"\ud800"}`,
		"{\"path\":\"x\",\"old_text\":\"b\",\"new_text\":\"\xff\"}",
		string(editArgs("x", " ", "")), string(editArgs("x", "b", "")) + "{}",
	} {
		check(raw, "tool execution failed", true)
	}
	check(string(editArgs("x", "a", "")), "请补充上下文", true)
	check(string(editArgs("x", "secret", "")), "请重新读取文件", true)
	check(string(editArgs("x", "b", "")), "x", false)
	checkDisk(t, name, "aa", 0600)
	for _, p := range []*probe{{name: "other", err: errNoMatch}, {name: "edit_file", err: errors.New(errNoMatch.Error())}} {
		r.Register(p)
		if got := r.Execute(t.Context(), schema.ToolCall{Name: p.name}); !got.IsError || got.Output != "tool execution failed" {
			t.Fatal(got)
		}
	}
}

func TestEditPaths(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "root")
	if err := os.MkdirAll(filepath.Join(dir, "d"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"outside": "x", "root/d/file": "x", "root/linked": "x", "root/readonly": "x", "root/bad": "x\xff"} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		os.Chmod(filepath.Join(dir, "readonly"), 0400),
		os.Link(filepath.Join(dir, "linked"), filepath.Join(dir, "alias")),
		os.Symlink("d/file", filepath.Join(dir, "link")),
		os.Symlink("d", filepath.Join(dir, "parent")),
		os.Symlink("../outside", filepath.Join(dir, "out")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	e := editor(t, dir)
	for _, name := range []string{"", "../outside", filepath.Join(base, "outside"), "d", "link", "parent/file", "out", "linked", "readonly", "bad", "missing/file", "d/../d/file", "./d/file", "d//file", "d\\file"} {
		if _, err := e.Execute(t.Context(), editArgs(name, "x", "y")); err == nil {
			t.Fatal(name)
		}
	}
	checkDisk(t, filepath.Join(base, "outside"), "x", 0600)
	checkDisk(t, filepath.Join(dir, "d/file"), "x", 0600)
	checkDisk(t, filepath.Join(dir, "linked"), "x", 0600)
	checkDisk(t, filepath.Join(dir, "bad"), "x\xff", 0600)
	checkDisk(t, filepath.Join(dir, "readonly"), "x", 0400)
	if _, err := os.Stat(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

type faultyEditRoot struct {
	editRoot
	stage   string
	cancel  context.CancelFunc
	reached bool
}

func (r *faultyEditRoot) OpenFile(name string, flags int, mode os.FileMode) (*os.File, error) {
	if flags&os.O_CREATE != 0 {
		switch r.stage {
		case "create":
			r.reached = true
			return nil, os.ErrPermission
		case "write":
			r.reached = true
			flags &^= os.O_WRONLY
		case "cancel":
			r.reached = true
			r.cancel()
		}
	}
	return r.editRoot.OpenFile(name, flags, mode)
}
func (r *faultyEditRoot) Rename(from, to string) error { r.reached = true; return os.ErrPermission }

func TestEditFaults(t *testing.T) {
	for _, stage := range []string{"before", "create", "write", "cancel", "rename"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "file")
			if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			e := editor(t, dir)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			root := &faultyEditRoot{editRoot: e.root, stage: stage, cancel: cancel}
			e.root = root
			if stage == "before" {
				cancel()
			}
			_, err := e.Execute(ctx, editArgs("file", "x", "changed"))
			if err == nil || root.reached != (stage != "before") || errors.Is(err, context.Canceled) != (stage == "before" || stage == "cancel") {
				t.Fatal(stage, err)
			}
			checkDisk(t, file, "x", 0600)
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatal(entries, err)
			}
		})
	}
}

func TestEditPreservesSpecialModeBits(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	const mode = 0750 | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	if err := os.Chmod(file, mode); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode() != mode {
		t.Logf("filesystem retained %v of %v", before.Mode(), mode)
	}
	if _, err := editor(t, dir).Execute(t.Context(), editArgs("file", "before", "after")); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, file, "after", before.Mode())
}
