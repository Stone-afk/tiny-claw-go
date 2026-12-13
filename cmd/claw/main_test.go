package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestCLIInputs(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, "你好，tiny-claw-go"},
		{"multiple", []string{"你好", "tiny-claw-go"}, "你好 tiny-claw-go"},
		{"empty", []string{""}, ""},
		{"quotes", []string{`a "quote"`, "line\nbreak"}, "a \"quote\" line\nbreak"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command("go", append([]string{"run", "."}, tt.args...)...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("run: %v\n%s", err, stderr.String())
			}
			want := "tiny-claw-go 启动\n"
			if tt.want != "" {
				want += tt.want + "\n"
			}
			if stdout.String() != want {
				t.Fatalf("stdout=%q want=%q", stdout.String(), want)
			}
			if strings.Count(stderr.String(), `tool_call_id="echo-1" name="echo" is_error=false`) != 1 || !strings.Contains(stderr.String(), "round=2") || !strings.Contains(stderr.String(), "task complete") {
				t.Fatalf("stderr=%q", stderr.String())
			}
		})
	}
}

func TestMockUsesObservation(t *testing.T) {
	model := mockProvider{}
	reply, err := model.Generate(context.Background(), []schema.Message{{Role: schema.RoleUser, Content: `a "quote"`}}, nil)
	if err != nil || len(reply.ToolCalls) != 1 {
		t.Fatalf("reply=%#v err=%v", reply, err)
	}
	result := (mockRegistry{}).Execute(context.Background(), reply.ToolCalls[0])
	if result.IsError || result.Output != `a "quote"` || result.ToolCallID != reply.ToolCalls[0].ID {
		t.Fatalf("result=%#v", result)
	}
	final, err := model.Generate(context.Background(), []schema.Message{{Role: schema.RoleUser, Content: "original"}, *reply, {Role: schema.RoleUser, Content: "changed tool output", ToolCallID: result.ToolCallID}}, nil)
	if err != nil || final.Content != "changed tool output" || len(final.ToolCalls) != 0 {
		t.Fatalf("final=%#v err=%v", final, err)
	}
}

func TestMockRegistryErrors(t *testing.T) {
	for _, tt := range []struct{ name, args string }{
		{"missing", `{"text":"x"}`}, {"echo", `{`}, {"echo", `{"text":42}`}, {"echo", `{}`}, {"echo", `null`}, {"echo", `{"text":null}`},
	} {
		result := (mockRegistry{}).Execute(context.Background(), schema.ToolCall{ID: "A", Name: tt.name, Arguments: json.RawMessage(tt.args)})
		if !result.IsError || result.ToolCallID != "A" || result.Output == "" {
			t.Fatalf("call=%#v result=%#v", tt, result)
		}
	}
}

func TestMockRegistryRequiresExactTextKey(t *testing.T) {
	for _, tt := range []struct {
		args, output string
		failed       bool
	}{
		{`{"TEXT":"value"}`, "", true},
		{`{"text":"actual","TEXT":"ignored"}`, "actual", false},
		{`{"TEXT":"ignored","text":"actual"}`, "actual", false},
		{`{"text":null,"TEXT":"value"}`, "", true},
		{`{"text":"","extra":{"items":[1,true]}}`, "", false},
		{`{"text":"actual","TEXT":42}`, "actual", false},
		{`{"text":"actual","extra":1e400}`, "actual", false},
	} {
		t.Run(tt.args, func(t *testing.T) {
			result := (mockRegistry{}).Execute(context.Background(), schema.ToolCall{ID: "case", Name: "echo", Arguments: json.RawMessage(tt.args)})
			if result.ToolCallID != "case" || result.IsError != tt.failed || !tt.failed && result.Output != tt.output {
				t.Fatalf("result=%#v", result)
			}
		})
	}
}
