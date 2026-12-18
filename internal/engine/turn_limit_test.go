package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func TestRunTurnLimit(t *testing.T) {
	for _, thinking := range []bool{false, true} {
		t.Run(fmt.Sprintf("thinking=%t", thinking), func(t *testing.T) {
			dir := t.TempDir()
			reader, err := tools.NewReadFileTool(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			reg := &recordingRegistry{Registry: tools.NewRegistry()}
			reg.Register(reader)
			requests, actions := 0, 0
			model := providerFunc(func(h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
				requests++
				if len(defs) == 0 {
					return &schema.Message{Role: schema.RoleAssistant, Content: "retry"}, nil
				}
				actions++
				if actions == 4 {
					if thinking {
						h = h[:len(h)-1]
					}
					checkReminder(t, h[len(h)-1], "read_file")
				}
				return &schema.Message{Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{missingRead(fmt.Sprint(actions))}}, nil
			})
			e := NewAgentEngine(model, reg, dir, thinking, false)
			e.MaxTurns = 4
			s := fresh(dir)
			err = e.Handle(t.Context(), s, "retry", nil)
			want := 4
			if thinking {
				want = 8
			}
			t.Logf("requests=%d actions=%d reads=%d err=%v", requests, actions, len(reg.results), err)
			if !errors.Is(err, ErrTurnLimit) || !strings.Contains(err.Error(), "4") || requests != want || actions != 4 || len(reg.results) != 4 {
				t.Fatal("unexpected budget or stop reason")
			}
			h := s.GetWorkingMemory(0)
			if len(h) != 10 || h[9].ToolCallID != "4" || !strings.Contains(h[9].Content, guide) {
				t.Fatal(h)
			}
			checkReminder(t, h[7], "read_file")
		})
	}
	for _, tc := range []struct {
		name                  string
		limit, actions, batch int
		stop                  string
	}{
		{"final answer", 2, 2, 2, ""},
		{"default", 0, 9, 1, ""},
		{"negative", -1, 9, 1, ""},
		{"tool budget", 0, 9, 1, "tools"},
		{"cancel", 1, 1, 1, "cancel"},
		{"last batch reminder", 1, 1, 3, "turns"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			actions := 0
			model := providerFunc(func([]schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
				actions++
				if tc.stop == "" && actions == tc.actions {
					return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
				}
				calls := make([]schema.ToolCall, tc.batch)
				for i := range calls {
					calls[i] = missingRead(fmt.Sprintf("%d-%d", actions, i))
				}
				return &schema.Message{Role: schema.RoleAssistant, ToolCalls: calls}, nil
			})
			reg := registryStub{execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
				if tc.stop == "cancel" {
					cancel()
				}
				return schema.ToolResult{IsError: true, Output: "failed"}
			}}
			dir := t.TempDir()
			e := NewAgentEngine(model, reg, dir, false, false)
			e.MaxTurns = tc.limit
			s := fresh(dir)
			err := e.Handle(ctx, s, "retry", nil)
			h := s.GetWorkingMemory(0)
			if actions != tc.actions {
				t.Fatalf("actions=%d err=%v", actions, err)
			}
			switch tc.stop {
			case "tools":
				if err == nil || errors.Is(err, ErrTurnLimit) || !strings.Contains(err.Error(), "tool call limit") || len(h) != 18 {
					t.Fatal(err, h)
				}
			case "turns":
				if !errors.Is(err, ErrTurnLimit) || len(h) != 6 {
					t.Fatal(err, h)
				}
				checkReminder(t, h[5], "read_file")
			case "cancel":
				if !errors.Is(err, context.Canceled) || len(h) != 1 {
					t.Fatal(err, h)
				}
			default:
				if err != nil || h[len(h)-1].Content != "done" {
					t.Fatal(err, h)
				}
			}
		})
	}
}
