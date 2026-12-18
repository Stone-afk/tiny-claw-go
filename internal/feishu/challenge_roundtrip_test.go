package feishu

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// Local SDK callback with test credentials. Only the decoded challenge is compared.
func TestChallengeValueRoundTrip(t *testing.T) {
	for _, mode := range []struct{ name, key string }{{"plain", ""}, {"signed", "test-key"}} {
		t.Run(mode.name, func(t *testing.T) {
			var runs, sends atomic.Int32
			f := modelFunc(func(context.Context, []schema.Message) (*schema.Message, error) {
				runs.Add(1)
				return &schema.Message{Role: schema.RoleAssistant, Content: "unexpected"}, nil
			})
			b, err := NewBot(t.Context(), "test-token", mode.key, time.Minute, engine.NewAgentEngine(f, tools.NewRegistry(), "sample", false, false), func(context.Context, string, string) error { sends.Add(1); return nil })
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct{ name, token, value string }{
				{"standard", "test-token", "abc123"},
				{"unicode", "test-token", "蓝🌱�"},
				{"wrongToken", "other", "abc123"},
				{"quote", "test-token", "A\"B"},
				{"backslash", "test-token", "A\\nB"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					raw, err := json.Marshal(map[string]string{"type": "url_verification", "token": tc.token, "challenge": tc.value})
					if err != nil {
						t.Fatal(err)
					}
					req := httptest.NewRequest("POST", "/webhook/event", strings.NewReader(string(raw)))
					if mode.key != "" {
						req = signedRequest(t, mode.key, string(raw))
					}
					w := httptest.NewRecorder()
					b.ServeHTTP(w, req)
					b.Wait()
					if runs.Load() != 0 || sends.Load() != 0 {
						t.Fatal("challenge started work")
					}
					if tc.token != "test-token" {
						if w.Code == 200 || strings.Contains(w.Body.String(), tc.value) {
							t.Error("wrong token accepted")
						}
						return
					}
					var got map[string]string
					if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil || got["challenge"] != tc.value {
						t.Errorf("HTTP %d, valid JSON=%t, got %q, want %q", w.Code, err == nil, got["challenge"], tc.value)
					}
				})
			}
		})
	}
}
