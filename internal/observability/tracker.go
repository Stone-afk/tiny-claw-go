// Package observability measures individual provider requests.
package observability

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
)

const (
	Failed   = "请求失败"
	Missing  = "缺用量"
	Unpriced = "缺报价"
	Priced   = "已估价"
)

type Rate struct{ Input, Output float64 }

type Call struct {
	schema.Usage
	Latency time.Duration
	Status  string
	CNY     float64
}

func (c Call) String() string {
	line := fmt.Sprintf("模型请求 latency=%s status=%s", c.Latency, c.Status)
	if c.Usage.Valid() {
		line += fmt.Sprintf(" input=%d output=%d", c.PromptTokens, c.CompletionTokens)
	}
	if c.Status == Priced {
		line += fmt.Sprintf(" 教学估算 CNY=%.7f", c.CNY)
	}
	return line
}

type CostTracker struct {
	next    provider.LLMProvider
	session *session.Session
	rate    *Rate
	missing atomic.Bool
	// Report must be safe for concurrent calls. Set it before first use.
	Report func(Call)
}

func NewCostTracker(next provider.LLMProvider, model string, s *session.Session) *CostTracker {
	t := &CostTracker{next: next, session: s, Report: func(c Call) { log.Print(c) }}
	if model == "deepseek-flash" {
		t.rate = &Rate{Input: 0.15, Output: 0.15}
	}
	return t
}

func (t *CostTracker) MissingUsage() bool { return t.missing.Load() }

func (t *CostTracker) Generate(ctx context.Context, h []schema.Message, defs []schema.ToolDefinition) (*schema.Message, error) {
	start := time.Now()
	msg, err := t.next.Generate(ctx, h, defs)
	c := Call{Latency: time.Since(start)}
	if msg != nil && msg.Usage.Valid() {
		c.Usage = *msg.Usage
	}
	switch {
	case err != nil:
		c.Status = Failed
	case !c.Usage.Valid():
		c.Status = Missing
		t.missing.Store(true)
	default:
		c.Status = Unpriced
		if t.rate != nil {
			c.Status = Priced
			c.CNY = (float64(c.PromptTokens)*t.rate.Input + float64(c.CompletionTokens)*t.rate.Output) / 1_000_000
		}
		if t.session != nil {
			t.session.RecordUsage(c.Usage, c.CNY, t.rate != nil)
		}
	}
	t.Report(c)
	return msg, err
}
