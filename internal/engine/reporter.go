package engine

import (
	"context"
	"strings"
	"unicode/utf8"
)

// Reporter belongs to one Run. Tool callbacks can overlap across parallel reads.
// Tool names are registry labels or a generic fallback. Arguments and results
// are untrusted and may contain private data.
type Reporter interface {
	OnThinking(context.Context)
	OnToolCall(ctx context.Context, name, args string)
	OnToolResult(ctx context.Context, name, result string, isError bool)
	OnMessage(ctx context.Context, content string)
}

func preview(output string) string {
	const limit = 200
	const marker = "…"
	output = strings.ToValidUTF8(output, "�")
	if len(output) <= limit {
		return output
	}
	end := limit - len(marker)
	for !utf8.RuneStart(output[end]) {
		end--
	}
	return output[:end] + marker
}
