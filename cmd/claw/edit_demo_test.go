package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type editTrace struct {
	tools.Registry
	calls []string
	fault string
}

func (r *editTrace) Execute(ctx context.Context, c schema.ToolCall) schema.ToolResult {
	r.calls = append(r.calls, c.ID+"/"+c.Name)
	result := r.Registry.Execute(ctx, c)
	switch r.fault {
	case c.ID:
		result.IsError = true
	case "id":
		result.ToolCallID = "wrong"
	case "content":
		if c.ID == "R" {
			result.Output = "wrong"
		}
	}
	return result
}

func TestEditDemo(t *testing.T) {
	const want = "[web]\r\n    port = 8081\r\n[admin]\r\n    port = 8080\r\n"
	for fault, count := range map[string]int{"": 3, "W": 1, "E": 2, "R": 3, "id": 1, "content": 3, "cleanup": 3} {
		t.Run("fault="+fault, func(t *testing.T) {
			r := &editTrace{Registry: tools.NewRegistry(), fault: fault}
			fs := demoFiles()
			closed := 0
			fs.closeRoot = func(c io.Closer) error { closed++; return c.Close() }
			var dst strings.Builder
			var removed string
			fs.remove = func(dir string) error {
				removed = dir
				if dst.Len() != 0 || closed != 3 {
					t.Fatal("premature output or open roots")
				}
				data, err := os.ReadFile(filepath.Join(dir, "demo", "ports.ini"))
				if err != nil || count >= 2 && string(data) != want || count == 1 && string(data) != initialPorts {
					t.Errorf("disk %q %v", data, err)
				}
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				if fault == "cleanup" {
					return os.ErrPermission
				}
				return nil
			}
			err := runEdit(t.Context(), fs, r, &dst)
			if (err == nil) != (fault == "") || err != nil && dst.Len() != 0 || err == nil && dst.String() != want {
				t.Fatal(dst.String(), err)
			}
			if fault == "R" && !strings.Contains(err.Error(), "未验证") {
				t.Fatal(err)
			}
			if _, err := os.Stat(removed); removed == "" || !os.IsNotExist(err) {
				t.Fatal("cleanup", err)
			}
			if !slices.Equal(r.calls, []string{"W/write_file", "E/edit_file", "R/read_file"}[:count]) {
				t.Fatal(r.calls)
			}
			var names []string
			for _, d := range r.GetAvailableTools() {
				names = append(names, d.Name)
			}
			slices.Sort(names)
			if !slices.Equal(names, []string{"bash", "edit_file", "read_file", "write_file"}) {
				t.Fatal(names)
			}
		})
	}
}
