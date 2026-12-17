package session

import (
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type Compactor struct {
	MaxChars       int // Byte threshold, not a token count.
	RetainLastMsgs int
}

func NewCompactor(maxChars, retainLastMsgs int) *Compactor {
	return &Compactor{MaxChars: maxChars, RetainLastMsgs: retainLastMsgs}
}

// EstimateBytes counts message bodies and raw call payloads, excluding protocol overhead.
func EstimateBytes(msgs []schema.Message) int {
	total := 0
	for _, m := range msgs {
		total += len(m.Content)
		for _, call := range m.ToolCalls {
			total += len(call.Name) + len(call.Arguments)
		}
	}
	return total
}

// Compact returns a read-only view. Only changed bodies need new storage.
func (c *Compactor) Compact(msgs []schema.Message) []schema.Message {
	if EstimateBytes(msgs) < c.MaxChars {
		return msgs
	}
	out := slices.Clone(msgs)
	protect := max(0, len(out)-c.RetainLastMsgs)
	for i, m := range out {
		result := m.Role == schema.RoleUser && m.ToolCallID != ""
		n := len(m.Content)
		switch {
		case i < protect && result && n > 200:
			out[i].Content = fmt.Sprintf("[早期工具结果已折叠，原文 %d 字节]", n)
		case i < protect && m.Role == schema.RoleAssistant && n > 200:
			out[i].Content = "[早期助手正文已折叠]"
		case i >= protect && result && n > 1000:
			out[i].Content = previewResult(m.Content)
		}
	}
	return out
}

func previewResult(body string) string {
	head, tail := 500, len(body)-500
	for head > 0 && !utf8.RuneStart(body[head]) {
		head--
	}
	for tail < len(body) && !utf8.RuneStart(body[tail]) {
		tail++
	}
	return fmt.Sprintf("%s\n\n...[内容过长，中间 %d 字节已被系统截断]...\n\n%s", body[:head], tail-head, body[tail:])
}
