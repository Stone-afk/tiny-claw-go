package tools

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriteFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r, err := NewReadFileTool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	reg := NewRegistry()
	reg.Register(w)
	reg.Register(r)
	ctx := t.Context()
	for _, raw := range []string{`{}`, `{"path":"new/a"}`, `{"path":"new/a","content":null}`, `{"Path":"x","content":""}`, `{"path":"x","content":1}`, `{"path":"x","content":"","extra":""}`, `{"path":"x","content":"","pa\u0074h":"x"}`, `{"path":"x","content":""}{}`, `{"path":"x","content":"\ud800"}`, `{"path":"x","content":"\udc00"}`, "{\"path\":\"x\",\"content\":\"\xff\"}"} {
		args := json.RawMessage(raw)
		got := reg.Execute(ctx, schema.ToolCall{ID: "F", Name: w.Name(), Arguments: args})
		if !got.IsError || got.Output != "tool execution failed" || got.ToolCallID != "F" || string(args) != raw {
			t.Fatal(got)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	for _, v := range []string{strings.Repeat("a", 8001), "短文", ""} {
		raw, _ := json.Marshal(map[string]string{"path": "new/sub/a", "content": v})
		got := reg.Execute(ctx, schema.ToolCall{ID: "G", Name: w.Name(), Arguments: raw})
		data, err := os.ReadFile(filepath.Join(dir, "new/sub/a"))
		if got.IsError || got.ToolCallID != "G" || got.Output != "new/sub/a" || err != nil || string(data) != v {
			t.Fatal(got, err)
		}
		read, err := r.Execute(ctx, []byte(`{"path":"new/sub/a"}`))
		if len(v) > 8000 {
			v = v[:8000] + "\n[已截断]"
		}
		if err != nil || read != v {
			t.Fatal(err)
		}
	}
	if _, err := w.Execute(ctx, []byte(`{"path":"unicode","content":"�\ud83d\ude00\\ud800"}`)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "unicode")); string(b) != `�😀\ud800` {
		t.Fatal(string(b))
	}
}

func TestWriteRefusal(t *testing.T) {
	dir := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := func(s string) string { return filepath.Join(dir, s) }
	outside := filepath.Join(t.TempDir(), "sentinel")
	check(os.WriteFile(outside, []byte("old"), 0600))
	check(os.Link(outside, path("hard")))
	check(os.WriteFile(path("old"), []byte("old"), 0600))
	check(os.Mkdir(path("folder"), 0700))
	check(syscall.Mkfifo(path("pipe"), 0600))
	for k, v := range map[string]string{"inside": "old", "link": "folder", "outside": outside, "broken": "fresh/../../outside", "loop": "loop"} {
		check(os.Symlink(v, path(k)))
	}
	w, err := NewWriteFileTool(dir)
	check(err)
	for _, p := range []string{"", ".", "/a", "C:/a", "new/../old", "fresh/../../outside", "new/./a", "new//a", "new/", "new/\x00", "new\\a", "hard", "inside", "link/a", "outside", "broken/a", "loop", "old/sub", "folder", "pipe"} {
		raw, _ := json.Marshal(map[string]string{"path": p, "content": "bad"})
		if out, err := w.Execute(t.Context(), raw); out != "" || err == nil {
			t.Fatal(p)
		}
	}
	for _, p := range []string{"fresh", "new", "folder/a"} {
		if _, err := os.Stat(path(p)); !os.IsNotExist(err) {
			t.Fatal(p)
		}
	}
	for _, p := range []string{outside, path("old")} {
		if b, err := os.ReadFile(p); err != nil || string(b) != "old" {
			t.Fatal(p)
		}
	}
	raw := []byte(`{"path":"folder/a","content":"ok"}`)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := w.Execute(ctx, raw); err != context.Canceled {
		t.Fatal(err)
	}
	check(os.Chmod(path("folder"), 0500))
	if _, err := w.Execute(t.Context(), raw); err == nil {
		t.Fatal("permission")
	}
	check(os.Chmod(path("folder"), 0700))
	_, err = w.Execute(t.Context(), raw)
	check(err)
	check(w.Close())
	if _, err := w.Execute(t.Context(), raw); err == nil {
		t.Fatal("closed")
	}
}

func TestToolDefinitionsAndIsolation(t *testing.T) {
	left, right := NewRegistry(), NewRegistry()
	for _, r := range []Registry{left, right} {
		w, err := NewWriteFileTool(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		b, err := NewBashToolWithRunner(t.TempDir(), func(_ context.Context, _, _ string, dst io.Writer) error {
			_, err := io.WriteString(dst, "original")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		r.Register(w)
		r.Register(b)
	}
	for _, def := range left.GetAvailableTools() {
		in := def.InputSchema.(map[string]any)
		if in["additionalProperties"] != false || in["type"] != "object" {
			t.Fatal(in)
		}
		in["required"].([]string)[0] = "bad"
		clear(in["properties"].(map[string]any))
	}
	for _, def := range left.GetAvailableTools() {
		in := def.InputSchema.(map[string]any)
		want := map[string][]string{"bash": {"command"}, "write_file": {"path", "content"}}[def.Name]
		if !slices.Equal(in["required"].([]string), want) || len(in["properties"].(map[string]any)) != len(want) {
			t.Fatal(in)
		}
	}
	replacement, err := NewBashToolWithRunner(t.TempDir(), func(_ context.Context, _, _ string, dst io.Writer) error {
		_, err := io.WriteString(dst, "new")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	left.Register(replacement)
	for i, r := range []Registry{left, right} {
		got := r.Execute(t.Context(), schema.ToolCall{ID: "V", Name: "bash", Arguments: []byte(versionArgs)})
		if got.Output != []string{"new", "original"}[i] {
			t.Fatal(got)
		}
	}
}

type interruptedRoot struct {
	*os.Root
	cancel context.CancelFunc
	writes int
}

func (r *interruptedRoot) MkdirAll(path string, mode os.FileMode) error {
	err := r.Root.MkdirAll(path, mode)
	if r.cancel != nil {
		r.cancel()
	}
	return err
}
func (r *interruptedRoot) WriteFile(path string, data []byte, mode os.FileMode) error {
	r.writes++
	if r.writes == 1 {
		if err := r.Root.WriteFile(path, data[:2], mode); err != nil {
			return err
		}
		return io.ErrShortWrite
	}
	return r.Root.WriteFile(path, data, mode)
}

func TestWriteInterruption(t *testing.T) {
	dir := t.TempDir()
	if w, err := NewWriteFileTool(filepath.Join(dir, "missing")); w != nil || err == nil {
		t.Fatal("missing root accepted")
	}
	snapshot := func(path string, want ...string) {
		t.Helper()
		entries, err := os.ReadDir(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Logf("%s entries=%v", path, names)
		if !slices.Equal(names, want) {
			t.Fatal(names)
		}
	}
	snapshot(".")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &interruptedRoot{Root: root, cancel: cancel}
	w := &WriteFileTool{root: r}
	args := []byte(`{"path":"p/f","content":"example"}`)
	if out, err := w.Execute(ctx, args); out != "" || err != context.Canceled || r.writes != 0 {
		t.Fatal(out, err, r.writes)
	}
	snapshot(".", "p")
	snapshot("p")
	r.cancel = nil
	for i, want := range []string{"ex", "example"} {
		out, err := w.Execute(t.Context(), args)
		if r.writes != i+1 || (i == 0 && (out != "" || err == nil || err.Error() != "cannot write file")) || (i == 1 && (err != nil || out != "p/f")) {
			t.Fatal(out, err, r.writes)
		}
		snapshot(".", "p")
		snapshot("p", "f")
		b, e := os.ReadFile(filepath.Join(dir, "p/f"))
		t.Logf("writes=%d disk=%q error=%v", r.writes, b, err)
		if e != nil || string(b) != want {
			t.Fatal(e, string(b))
		}
	}
}
