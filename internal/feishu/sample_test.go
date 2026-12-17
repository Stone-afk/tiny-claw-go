package feishu

import (
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestSampleReadOnly(t *testing.T) {
	err := WithSample(func(dir string, r tools.Registry) error {
		if defs := r.GetAvailableTools(); len(defs) != 1 || defs[0].Name != "read_file" {
			t.Fatalf("tools: %v", defs)
		}
		for _, name := range []string{"bash", "write_file", "edit_file"} {
			got := r.Execute(t.Context(), schema.ToolCall{ID: "fake", Name: name, Arguments: []byte(`{"path":"README.md","content":"changed","command":"go version"}`)})
			if !got.IsError || got.Output != "unknown tool" || got.ToolCallID != "fake" {
				t.Errorf("%s: %+v", name, got)
			}
		}
		for _, args := range []string{`{"path":"../README.md"}`, `{"path":"/etc/hosts"}`} {
			if got := r.Execute(t.Context(), schema.ToolCall{Name: "read_file", Arguments: []byte(args)}); !got.IsError {
				t.Error("escaped sample")
			}
		}
		if got := r.Execute(t.Context(), schema.ToolCall{Name: "read_file", Arguments: []byte(`{"path":"README.md"}`)}); got.IsError || got.Output != "demo-release=blue" {
			t.Error("sample modified")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
