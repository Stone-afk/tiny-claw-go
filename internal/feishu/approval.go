package feishu

import (
	"context"
	"crypto/rand"
	"strings"
	"sync"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// ApprovalManager is shared by the callback and the workspace registries.
// Its address keys the run's reporter so a different manager cannot reuse it.
type ApprovalManager struct {
	approver string
	timeout  time.Duration
	mu       sync.Mutex
	pending  map[string]*approval
}

type approval struct {
	run      *FeishuReporter
	call     schema.ToolCall
	ctx      context.Context
	decision chan bool
}

func NewApprovalManager(approver string, timeout time.Duration) *ApprovalManager {
	return &ApprovalManager{approver: approver, timeout: timeout, pending: make(map[string]*approval)}
}

func (m *ApprovalManager) valid() bool {
	return m != nil && m.timeout > 0 && strings.TrimSpace(m.approver) != ""
}

func (a *approval) active() bool {
	deadline, ok := a.ctx.Deadline()
	return ok && a.ctx.Err() == nil && time.Now().Before(deadline)
}

// Middleware implements the offline color exercise policy only.
func (m *ApprovalManager) Middleware(ctx context.Context, call schema.ToolCall) (bool, string) {
	if call.Name != "write_file" {
		return true, ""
	}
	target := tools.WriteFilePath(call.Arguments)
	switch target {
	case "draft-colors.txt":
		return true, ""
	case "approved-summary.txt":
	default:
		return false, "write denied"
	}
	run, _ := ctx.Value(m).(*FeishuReporter)
	if !m.valid() || run == nil || run.runID == 0 || strings.TrimSpace(run.chatID) == "" || run.send == nil || strings.TrimSpace(call.ID) == "" {
		return false, "approval unavailable"
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	a := &approval{run: run, call: call, ctx: ctx, decision: make(chan bool, 1)}
	if !a.active() {
		return false, "approval expired"
	}

	id := rand.Text()
	m.mu.Lock()
	for m.pending[id] != nil {
		id = rand.Text()
	}
	m.pending[id] = a
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.pending[id] == a {
			delete(m.pending, id)
		}
		m.mu.Unlock()
	}()

	// A synchronous reply may already be buffered when delivery fails.
	if run.notify(ctx, target+" approve "+id+" reject "+id) != nil {
		return false, "approval notification failed"
	}
	select {
	case allowed := <-a.decision:
		if !allowed {
			return false, "approval rejected"
		}
		if a.active() {
			return true, ""
		}
	case <-ctx.Done():
	}
	return false, "approval expired or canceled"
}

// Resolve consumes at most one decision from a verified user event.
func (m *ApprovalManager) Resolve(id, chat, user string, allowed bool) bool {
	m.mu.Lock()
	a := m.pending[id]
	if a == nil || a.run.chatID != chat || m.approver != user || !a.active() {
		m.mu.Unlock()
		return false
	}
	delete(m.pending, id)
	m.mu.Unlock()
	a.decision <- allowed
	return true
}
