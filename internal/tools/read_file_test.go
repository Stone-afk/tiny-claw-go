package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fileRegistry(t *testing.T, dir string) Registry {
	t.Helper()
	tool, err := NewReadFileTool(dir)
	must(t, err)
	t.Cleanup(func() { must(t, tool.Close()) })
	r := NewRegistry()
	r.Register(tool)
	return r
}

func readCall(id, path string) schema.ToolCall {
	args, _ := json.Marshal(map[string]string{"path": path})
	return schema.ToolCall{ID: id, Name: "read_file", Arguments: args}
}

func checkRead(t *testing.T, r Registry, id, want string) {
	t.Helper()
	got := r.Execute(t.Context(), readCall(id, "hello.txt"))
	if got != (schema.ToolResult{ToolCallID: id, Output: want}) {
		t.Fatal("wrong result", id, len(got.Output), got.IsError)
	}
}

func TestReadFileRoot(t *testing.T) {
	a, b, c := t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(c)
	for dir, value := range map[string]string{a: "早安", b: "outside", c: "cwd"} {
		must(t, os.WriteFile(filepath.Join(dir, "hello.txt"), []byte(value), 0600))
	}
	r := fileRegistry(t, a)
	checkRead(t, fileRegistry(t, b), "B", "outside")
	checkRead(t, r, "R1", "早安")
	d := r.GetAvailableTools()[0]
	d.InputSchema.(map[string]any)["properties"].(map[string]any)["path"] = nil
	schemaJSON, _ := json.Marshal(r.GetAvailableTools()[0].InputSchema)
	if string(schemaJSON) != `{"properties":{"path":{"type":"string"}},"required":["path"],"type":"object"}` {
		t.Fatal(string(schemaJSON))
	}
	rel, err := filepath.Rel(a, filepath.Join(b, "hello.txt"))
	must(t, err)
	links := map[string]string{"safe": "hello.txt", "escape": rel, "absolute": filepath.Join(a, "hello.txt"), "broken": "missing", "loop": "loop"}
	for name, dest := range links {
		must(t, os.Symlink(dest, filepath.Join(a, name)))
	}
	if got := r.Execute(t.Context(), readCall("S", "safe")); got.IsError || got.Output != "早安" {
		t.Fatal(got)
	}
	must(t, os.Mkdir(filepath.Join(a, "sub"), 0700))
	must(t, syscall.Mkfifo(filepath.Join(a, "pipe"), 0600))
	denied := filepath.Join(a, "private")
	must(t, os.WriteFile(denied, []byte("hidden"), 0000))
	before, err := os.ReadDir(a)
	must(t, err)
	reject := func(t *testing.T, call schema.ToolCall, want string) {
		t.Helper()
		done := make(chan schema.ToolResult, 1)
		go func() { done <- r.Execute(t.Context(), call) }()
		select {
		case f := <-done:
			if f.ToolCallID != "F" || !f.IsError || f.Output != want {
				t.Fatal(f)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("blocked")
		}
		checkRead(t, r, "G", "早安")
	}
	t.Run("permission", func(t *testing.T) {
		if f, err := os.Open(denied); err == nil {
			f.Close()
			t.Skip("privileged user bypasses file permissions")
		} else if !errors.Is(err, os.ErrPermission) {
			t.Fatal(err)
		}
		reject(t, readCall("F", "private"), "permission denied")
	})
	for _, path := range []string{"", "missing", filepath.Join(a, "hello.txt"), "../hello.txt", "sub/../hello.txt", "C:/hello.txt", `C:\hello.txt`, "escape", "absolute", "broken", "loop", "sub", "pipe"} {
		t.Run("path/"+filepath.Base(path), func(t *testing.T) {
			want := "tool execution failed"
			if path == "missing" || path == "broken" {
				want = "no such file or directory"
			}
			reject(t, readCall("F", path), want)
		})
	}
	for _, raw := range []string{"", "{", "{}", `{"PATH":"hello.txt"}`, `{"path":null}`, `{"path":4}`, `[]`} {
		t.Run("args/"+raw, func(t *testing.T) {
			reject(t, schema.ToolCall{ID: "F", Name: "read_file", Arguments: json.RawMessage(raw)}, "tool execution failed")
		})
	}
	after, err := os.ReadDir(a)
	must(t, err)
	if len(before) != len(after) {
		t.Fatal("entries changed")
	}
	for i, e := range after {
		if e.Name() != before[i].Name() {
			t.Fatal("entry changed")
		}
		if dest, ok := links[e.Name()]; ok {
			got, err := os.Readlink(filepath.Join(a, e.Name()))
			must(t, err)
			if got != dest {
				t.Fatal("link changed")
			}
		}
	}
	info, err := os.Stat(denied)
	must(t, err)
	if info.Mode().Perm() != 0 {
		t.Fatal("permissions changed")
	}
	for dir, value := range map[string]string{a: "早安", b: "outside", c: "cwd"} {
		path := filepath.Join(dir, "hello.txt")
		data, err := os.ReadFile(path)
		must(t, err)
		info, err := os.Stat(path)
		must(t, err)
		if string(data) != value || info.Mode().Perm() != 0600 {
			t.Fatal("file changed")
		}
	}
}

type counter struct {
	io.Reader
	n int
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n += n
	return n, err
}

func TestPreview(t *testing.T) {
	a := strings.Repeat("a", 8000)
	cut := "\n[已截断]"
	for _, tc := range []struct {
		name, in, want string
		fail           bool
	}{
		{"empty", "", "", false},
		{"short", "早安", "早安", false},
		{"limit", a, a, false},
		{"over", a + "a", a + cut, false},
		{"large", strings.Repeat("a", 1<<20), a + cut, false},
		{"exact rune", a[:7997] + "中b", a[:7997] + "中" + cut, false},
		{"cross", a[:7999] + "中", a[:7999] + cut, false},
		{"last byte", a[:7999] + "é", a[:7999] + cut, false},
		{"partial", a[:7999] + "\xe4\xb8", "", true},
		{"invalid seen", a[:7999] + "\xe4A", "", true},
		{"partial four", a[:7999] + "\xf0\x9f\x98", "", true},
		{"four", a[:7999] + "😀", a[:7999] + cut, false},
		{"invalid", "a\xff", "", true},
		{"short partial", "a\xe4\xb8", "", true},
		{"replacement", "a�", "a�", false},
		{"outside", a + "\xff", a + cut, false},
		{"lead outside", a + "\xe4", a + cut, false},
		{"invalid continuation at probe", a[:7999] + "\xe4\xff", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			must(t, os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("早安"), 0600))
			path := filepath.Join(dir, "data")
			must(t, os.WriteFile(path, []byte(tc.in), 0600))
			f, err := os.Open(path)
			must(t, err)
			c := &counter{Reader: f}
			out, err := preview(c, int64(len(tc.in)))
			must(t, f.Close())
			if c.n != min(8001, len(tc.in)) || out != tc.want || (err != nil) != tc.fail {
				t.Fatalf("read=%d out=%d err=%v", c.n, len(out), err)
			}
			t.Logf("source=%d output=%d rejected=%t", c.n, len(out), tc.fail)
			r := fileRegistry(t, dir)
			got := r.Execute(t.Context(), readCall(tc.name, "data"))
			if got.ToolCallID != tc.name || got.IsError != tc.fail || (!tc.fail && got.Output != tc.want) || (tc.fail && got.Output != "tool execution failed") {
				t.Fatal("registry preview mismatch")
			}
			checkRead(t, r, "G", "早安")
		})
	}
	bad := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if out, err := preview(bad, 10); err == nil || out != "" {
		t.Fatal("partial returned")
	}
}

func TestReadFileLifetime(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("ok"), 0600))
	r := NewRegistry()
	for range 2 {
		tool, err := NewReadFileTool(dir)
		must(t, err)
		r.Register(tool)
		defer func() {
			must(t, tool.Close())
			if out, err := tool.Execute(t.Context(), readCall("A", "hello.txt").Arguments); err == nil || out != "" {
				t.Fatal("reopened")
			}
		}()
	}
	if _, err := NewReadFileTool(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("opened missing root")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := r.Execute(ctx, readCall("F", "hello.txt")); !got.IsError || got.ToolCallID != "F" {
		t.Fatal(got)
	}
	checkRead(t, r, "G", "ok")
}
