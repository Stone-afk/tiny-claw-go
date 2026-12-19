package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/feishu"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type readmeModel struct{}

func (readmeModel) Generate(_ context.Context, h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
	reply := &schema.Message{Role: schema.RoleAssistant}
	last := h[len(h)-1]
	if last.ToolCallID == "read" {
		reply.Content = last.Content
	} else {
		reply.ToolCalls = []schema.ToolCall{{ID: "read", Name: "read_file", Arguments: []byte(`{"path":"README.md"}`)}}
	}
	return reply, nil
}

// Exercise the SDK in memory. No listener, platform client or real credentials.
func runFeishuDemo(ctx context.Context, out io.Writer) error {
	return feishu.WithSample(func(dir string, registry tools.Registry) error {
		agent := engine.NewAgentEngine(readmeModel{}, registry, dir, false, false)
		var sent strings.Builder
		var mu sync.Mutex
		bot, err := feishu.NewBot(ctx, "local-test", "", 5*time.Second, agent, func(_ context.Context, id, text string) error {
			mu.Lock()
			defer mu.Unlock()
			_, err := fmt.Fprintln(&sent, id, text)
			return err
		})
		if err != nil {
			return err
		}
		const event = `{"schema":"2.0","header":{"event_type":"im.message.receive_v1","token":"local-test"},"event":{"message":{"chat_id":"chat_test_A","message_type":"text","content":"{\"text\":\"读 README.md\"}"}}}`
		w := httptest.NewRecorder()
		bot.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/event", strings.NewReader(event)))
		bot.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w.Code != 200 || !strings.Contains(sent.String(), "chat_test_A demo-release=blue") {
			return errors.New("Feishu demo failed")
		}
		_, err = io.WriteString(out, sent.String())
		return err
	})
}
