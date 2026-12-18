package engine

import (
	"fmt"

	"github.com/stone/tiny-claw-go/internal/schema"
)

// ReminderInjector observes completed calls in request order for one Run.
// Its zero value starts with no failures.
type ReminderInjector struct {
	failures map[operation]int
}

// Equivalent JSON with different whitespace or field order has different raw bytes.
type operation struct {
	name, arguments string
}

// CheckAndInject returns a reminder only on the third failure since any success.
func (r *ReminderInjector) CheckAndInject(call schema.ToolCall, result schema.ToolResult) *schema.Message {
	if !result.IsError {
		clear(r.failures)
		return nil
	}
	if r.failures == nil {
		r.failures = make(map[operation]int)
	}
	key := operation{call.Name, string(call.Arguments)}
	r.failures[key]++
	if r.failures[key] != 3 {
		return nil
	}
	return &schema.Message{Role: schema.RoleUser, Content: fmt.Sprintf("[SYSTEM REMINDER 警告] %s 相同参数已失败 3 次，请换方案或报告缺少的输入。", call.Name)}
}
