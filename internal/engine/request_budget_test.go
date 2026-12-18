package engine

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestRequestBudgetRounds(t *testing.T) {
	logText := "START" + strings.Repeat("x", 3992) + "END"
	sys := schema.Message{Role: schema.RoleSystem, Content: "sys"}
	// The first thought moves the old result out of the last six positions.
	old := assistant("")
	old.ToolCalls = []schema.ToolCall{{ID: "old", Name: "read"}}
	result := user(logText)
	result.ToolCallID = "old"
	var s session.Session
	s.Append(old, result, user("1"), assistant("2"), user("3"), assistant("4"))
	action := assistant("")
	action.ToolCalls = []schema.ToolCall{{ID: "a", Name: "read", Arguments: []byte("1")}, {ID: "b", Name: "read", Arguments: []byte("2")}}
	replies := []schema.Message{assistant("think"), action, assistant("again"), assistant("done")}
	var requests [][]schema.Message
	model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
		i := len(requests)
		if i >= len(replies) || len(defs) != i%2 {
			t.Fatalf("request %d tools %v", i, defs)
		}
		requests = append(requests, slices.Clone(h))
		return &replies[i], nil
	})
	reg := registryStub{
		definitions: func() []schema.ToolDefinition { return []schema.ToolDefinition{{Name: "read"}} },
		execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
			if c.ID == "a" {
				return schema.ToolResult{Output: logText}
			}
			return schema.ToolResult{Output: "short"}
		},
	}
	e := NewAgentEngine(model, reg, "", true, false)
	builds := 0
	e.buildPrompt = func(string, bool) schema.Message { builds++; return sys }
	if err := e.Handle(t.Context(), &s, "5", nil); err != nil {
		t.Fatal(err)
	}
	full := s.GetWorkingMemory(0)
	if builds != 1 || len(requests) != 4 || len(full) != 11 || full[7].Content != "think" || full[10].Content != "again\ndone" || full[1].Content != logText || full[8].Content != logText {
		t.Fatalf("builds=%d requests=%d history=%d or altered logs", builds, len(requests), len(full))
	}
	preview := logText[:500] + "\n\n...[内容过长，中间 3000 字节已被系统截断]...\n\n" + logText[3500:]
	for i, end := range []int{7, 7, 10, 10} {
		want := append([]schema.Message{sys}, full[:end]...)
		if i%2 == 1 {
			want = append(want, replies[i-1])
		}
		want[2].Content = preview
		if i > 0 {
			want[2].Content = "[早期工具结果已折叠，原文 4000 字节]"
		}
		if i >= 2 {
			want[9] = schema.Message{Role: schema.RoleUser, ToolCallID: "a", Content: preview}
			want[10] = schema.Message{Role: schema.RoleUser, ToolCallID: "b", Content: "short"}
		}
		if !reflect.DeepEqual(requests[i], want) {
			t.Fatalf("request %d differs from expected window", i)
		}
	}
}

func TestRequestBudgetLimits(t *testing.T) {
	huge := strings.Repeat("密", 1001)
	marker := "\n\n...[内容过长，中间 1 字节已被系统截断]...\n\n"
	for _, tc := range []struct {
		name, system, input, thought, stage string
		limit, estimate, calls              int
	}{
		{"system", huge, "x", "", "Action", 3000, 3004, 0},
		{"user", "s", huge, "unused", "Thinking", 3000, 3004, 0},
		{"afterThinking", "s", "u", "secret", "Action", 7, 8, 1},
		{"equal", "s", "u", "", "", 2, 2, 1},
		{"arguments", "", "u", "", "Action", 3000, 3008, 0},
		{"marker", "", "u", "", "Action", 1005, 1005 + len(marker), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s session.Session
			call := assistant("")
			call.ToolCalls = []schema.ToolCall{{ID: "id", Name: "read"}}
			result := user("")
			result.ToolCallID = "id"
			switch tc.name {
			case "arguments":
				call.ToolCalls[0].Arguments = []byte(huge)
				s.Append(call, result)
			case "marker":
				result.Content = strings.Repeat("x", 1001)
				s.Append(call, result)
			}
			calls := 0
			model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
				calls++
				reply := assistant(tc.thought)
				return &reply, nil
			})
			e := NewAgentEngine(model, registryStub{}, "", tc.thought != "", false)
			if e.MaxRequestBytes != 3000 {
				t.Fatal(e.MaxRequestBytes)
			}
			e.MaxRequestBytes = tc.limit
			e.buildPrompt = func(string, bool) schema.Message { return schema.Message{Role: schema.RoleSystem, Content: tc.system} }
			before := s.GetWorkingMemory(0)
			err := e.Handle(t.Context(), &s, tc.input, nil)
			if calls != tc.calls {
				t.Fatalf("provider calls=%d, want %d", calls, tc.calls)
			}
			if tc.stage == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			want := fmt.Sprintf("%s request byte budget exceeded (estimated=%d, limit=%d)", tc.stage, tc.estimate, tc.limit)
			if err == nil || err.Error() != want {
				t.Fatalf("got %v want %s", err, want)
			}
			history := append(before, user(tc.input))

			if !reflect.DeepEqual(s.GetWorkingMemory(0), history) {
				t.Fatal("original history changed")
			}
		})
	}
}
