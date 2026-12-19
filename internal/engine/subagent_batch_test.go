package engine

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestSubagentParallel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 2)
		release := make(chan struct{})
		report := new(traceReporter)
		reg := registryStub{definitions: func() []schema.ToolDefinition { return []schema.ToolDefinition{{Name: "read_file"}} },
			execute: func(_ context.Context, c schema.ToolCall) schema.ToolResult {
				started <- c.ID
				if c.ID == "A" {
					<-release
				}
				return schema.ToolResult{ToolCallID: c.ID, Output: "private" + c.ID}
			}}
		model := providerFunc(func(h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
			if len(h) == 2 {
				return subReply("", missingRead("A"), missingRead("B")), nil
			}
			if len(h) != 5 || h[3].ToolCallID != "A" || h[3].Content != "privateA" || h[4].ToolCallID != "B" || h[4].Content != "privateB" {
				t.Errorf("out of order: %+v", h)
			}
			return subReply("ok"), nil
		})
		e := NewAgentEngine(model, nil, "", false, false)
		done := make(chan bool, 1)
		go func() {
			out, err := e.RunSub(t.Context(), "find", reg, report)
			done <- out == "ok" && err == nil
		}()
		synctest.Wait()
		if len(started) != 2 || len(done) != 0 || len(report.events) != 3 {
			t.Errorf("reads=%d done=%d events=%v", len(started), len(done), report.events)
		}
		close(release)
		if !<-done {
			t.Fatal("delegation failed")
		}
		slices.Sort(report.events)
		const call = "[Subagent] read_file"
		const result = call + ":false:"
		if !slices.Equal(report.events, []string{call, call, result, result}) {
			t.Fatal(report.events)
		}
	})
}
