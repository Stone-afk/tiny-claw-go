package feishu

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

// ApprovalManager is shared by the callback and the workspace registries.
// Its address keys the run's reporter so a different manager cannot reuse it.
type ApprovalManager struct {
	approver    string
	timeout     time.Duration
	mu          sync.Mutex
	pending     map[string]*approval
	activeCalls map[callKey]bool
}

type callKey struct{ chat, id string }

type approval struct {
	run      *FeishuReporter
	call     schema.ToolCall
	ctx      context.Context
	decision chan bool
}

func NewApprovalManager(approver string, timeout time.Duration) *ApprovalManager {
	return &ApprovalManager{approver: approver, timeout: timeout, pending: make(map[string]*approval), activeCalls: make(map[callKey]bool)}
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
	return m.request(ctx, call, target)
}

// AgentOps permits only the sample correction and an in-memory reload.
func (m *ApprovalManager) AgentOps(ctx context.Context, call schema.ToolCall) (bool, string) {
	if call.Name == "read_file" {
		return true, ""
	}
	var fields map[string]string
	if !validPayload(call.Arguments) || json.Unmarshal(call.Arguments, &fields) != nil || fields == nil {
		return false, "invalid arguments"
	}
	switch call.Name {
	case "edit_file":
		old, newText := fields["old_text"], fields["new_text"]
		if len(fields) == 3 && fields["path"] == "nginx.conf" && (old == "locat / {" && newText == "location / {" || old == "locat" && newText == "location") {
			return m.request(ctx, call, fmt.Sprintf("edit_file nginx.conf %q → %q", old, newText))
		}
	case "simulate_reload":
		if len(fields) == 0 {
			return m.request(ctx, call, "simulate_reload 模拟重载（仅计数）")
		}
	}
	return false, "operation denied"
}

func (m *ApprovalManager) request(ctx context.Context, call schema.ToolCall, target string) (bool, string) {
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

	key := callKey{run.chatID, call.ID}
	id := rand.Text()
	m.mu.Lock()
	if m.activeCalls[key] {
		m.mu.Unlock()
		return false, "approval already pending"
	}
	m.activeCalls[key] = true
	for m.pending[id] != nil {
		id = rand.Text()
	}
	m.pending[id] = a
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.activeCalls, key)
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
