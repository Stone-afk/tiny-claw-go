package feishu

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// Only in-memory fixtures. Run with the helpers in bot_test.go.
// The outer event and its nested content are decoded separately.
func TestCallbackFieldIntegrity(t *testing.T) {
	const validID = "group_A"
	const validText = "hello"
	sample := event(validID, validText)
	chat := func(encoded string) string { return strings.Replace(sample, validID, encoded, 1) }
	text := func(encoded string) string { return strings.Replace(sample, validText, encoded, 1) }
	for _, mode := range []struct{ name, key string }{{"plain", ""}, {"signed", "test-key"}} {
		for _, tc := range []struct{ name, body, wantID, wantText string }{
			{"normal", sample, validID, validText},
			{"pair", text("\\\\ud83c\\\\udf31"), validID, "🌱"},
			{"replacement", chat("group_\\ufffd"), "group_�", validText},
			{"literal", event(validID, "\\ud800"), validID, "\\ud800"},
			{"incompleteChat", chat("group_\\ud800"), "", ""},
			{"incompleteText", text("\\\\ud800"), "", ""},
			{"conflictingChat", strings.Replace(sample, "\"chat_id\":\"group_A\"", "\"chat_id\":\"group_A\",\"chat_id\":\"group_B\"", 1), "", ""},
		} {
			t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
				if !utf8.ValidString(tc.body) {
					t.Fatal("fixture must be valid UTF-8")
				}
				var runs, sends int
				var gotID, gotText string
				f := modelFunc(func(_ context.Context, h []schema.Message) (*schema.Message, error) {
					runs++
					gotText = h[1].Content
					return &schema.Message{Role: schema.RoleAssistant, Content: "ok"}, nil
				})
				bot, err := NewBot(t.Context(), "test-token", mode.key, time.Minute, engine.NewAgentEngine(f, tools.NewRegistry(), "sample", false, false),
					func(_ context.Context, id, _ string) error { sends++; gotID = id; return nil })
				if err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				if mode.key == "" {
					w = post(bot, tc.body)
				} else {
					bot.ServeHTTP(w, signedRequest(t, mode.key, tc.body))
				}
				bot.Wait()
				want := 0
				if tc.wantID != "" {
					want = 1
				}
				if runs != want || sends != want || gotID != tc.wantID || gotText != tc.wantText {
					t.Errorf("HTTP %d, model=%d sender=%d, want %d each, chat=%+q prompt=%+q", w.Code, runs, sends, want, gotID, gotText)
				}
			})
		}
	}
}
