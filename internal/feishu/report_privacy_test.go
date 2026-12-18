package feishu

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// Uses bot_test.go helpers and a single in-memory SDK request. Run in isolation
// because the engine has its own stderr logger, separate from log.Default.
func TestReporterMetadataPrivacy(t *testing.T) {
	const prompt, plan = "INPUT_SENTINEL", "PLAN_SENTINEL"
	dst := filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	previous := os.Stderr
	defer func() { os.Stderr = previous }()
	defer log.SetOutput(log.Writer())
	os.Stderr = f
	log.SetOutput(f)

	var sent []string
	var rejected bool
	model := modelFunc(func(_ context.Context, h []schema.Message) (*schema.Message, error) {
		m := &schema.Message{Role: schema.RoleAssistant}
		switch len(h) {
		case 2, 4:
			m.Content = plan
		case 3:
			// The Action contains no message. Only its tool metadata reuses data.
			m.ToolCalls = []schema.ToolCall{{ID: h[1].Content, Name: h[2].Content, Arguments: []byte("{}")}}
		case 5:
			rejected = h[3].ToolCallID == prompt && h[3].Content == "unknown tool"
			m.Content = "done"
		default:
			return nil, errors.New("unexpected history")
		}
		return m, nil
	})
	err = WithSample(func(dir string, r tools.Registry) error {
		b, err := NewBot(t.Context(), "test-token", "", time.Minute, engine.NewAgentEngine(model, r, dir, true, false),
			func(_ context.Context, _, text string) error {
				sent = append(sent, text)
				if text == "done" {
					return errors.New("ERROR_SENTINEL")
				}
				return nil
			})
		if err != nil {
			return err
		}
		w := post(b, event("test_chat", prompt))
		b.Wait()
		if w.Code != 200 {
			return errors.New("missing acknowledgement")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rejected {
		t.Fatal("expected generic refusal paired with the original ID")
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "delivery failed") {
		t.Error("missing delivery failure")
	}
	for _, marker := range []string{prompt, plan, "ERROR_SENTINEL", "test-token"} {
		if strings.Contains(string(raw), marker) {
			t.Errorf("stderr retained %s", marker)
		}
		if strings.Contains(strings.Join(sent, " "), marker) {
			t.Errorf("progress retained %s", marker)
		}
	}
}
