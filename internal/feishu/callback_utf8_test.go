package feishu

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// Run with bot_test.go in a disposable copy. The test uses only in-memory
// requests, a fake model, and a counting sender. It opens no listener.
func TestCallbackUTF8Boundary(t *testing.T) {
	for _, tc := range []struct {
		name, eventBody string
	}{
		{"text", event("chat_test_A", "sample_value")},
		{"chatID", event("sample_value", "example")},
	} {
		for _, fixture := range []struct {
			name, value string
			want        int32
		}{
			{"complete", "蓝", 1},
			{"incomplete", "蓝"[:2], 0},
		} {
			t.Run(tc.name+"/"+fixture.name, func(t *testing.T) {
				// Substitute after encoding so json.Marshal cannot normalize the sample.
				body := strings.Replace(tc.eventBody, "sample_value", fixture.value, 1)
				if utf8.ValidString(body) != (fixture.want == 1) {
					t.Fatal("unexpected fixture encoding")
				}
				var runs, sends atomic.Int32
				bot := newTestBot(t, t.Context(), tools.NewRegistry(), func(context.Context, []schema.Message) (*schema.Message, error) {
					runs.Add(1)
					return &schema.Message{Role: schema.RoleAssistant, Content: "ok"}, nil
				}, func(context.Context, string, string) error {
					sends.Add(1)
					return nil
				})
				w := post(bot, body)
				bot.Wait()
				if runs.Load() != fixture.want || sends.Load() != fixture.want {
					t.Errorf("HTTP %d, model=%d sender=%d, want %d each", w.Code, runs.Load(), sends.Load(), fixture.want)
				}
			})
		}
	}
}
