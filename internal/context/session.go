// Package session keeps in-process conversation history and request ordering.
package session

import (
	"container/list"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
)

type SessionManager struct {
	mu       sync.Mutex
	sessions map[string]*Session
}

func (m *SessionManager) GetOrCreate(id, workDir string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		return s
	}
	if m.sessions == nil {
		m.sessions = make(map[string]*Session)
	}
	now := time.Now()
	s := &Session{ID: id, WorkDir: workDir, CreatedAt: now, UpdatedAt: now}
	m.sessions[id] = s
	return s
}

type Session struct {
	// Immutable after creation.
	ID, WorkDir string
	CreatedAt   time.Time

	mu        sync.RWMutex
	UpdatedAt time.Time // Use LastUpdated during concurrent access.
	history   []schema.Message
	totals    Totals

	queueMu sync.Mutex
	queue   list.List
}

func (s *Session) LastUpdated() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.UpdatedAt
}

type Totals struct {
	schema.Usage
	CNY      float64
	Unpriced bool
}

func (s *Session) RecordUsage(u schema.Usage, cny float64, priced bool) {
	if !u.Valid() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.totals.PromptTokens += u.PromptTokens
	s.totals.CompletionTokens += u.CompletionTokens
	if priced {
		s.totals.CNY += cny
	} else {
		s.totals.Unpriced = true
	}
}

func (s *Session) UsageSnapshot() Totals {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.totals
}

// Append publishes a batch atomically. Usage, tool calls and arguments must
// remain read-only after publication, including in working memory snapshots.
func (s *Session) Append(messages ...schema.Message) {
	if len(messages) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, messages...)
	s.UpdatedAt = time.Now()
}

func (s *Session) GetWorkingMemory(limit int) []schema.Message {
	memory, _ := s.WorkingWindow(limit)
	return memory
}

// WorkingWindow reports whether the request lost earlier history.
func (s *Session) WorkingWindow(limit int) ([]schema.Message, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h := s.history
	if limit > 0 && limit < len(h) {
		h = h[len(h)-limit:]
		for len(h) > 0 && h[0].Role == schema.RoleUser && h[0].ToolCallID != "" {
			h = h[1:]
		}
	}
	return slices.Clone(h), len(h) < len(s.history)
}

// Enqueue reserves a FIFO position before the caller starts a worker.
// Invoke the returned function once, even if ctx has already expired.
func (s *Session) Enqueue(ctx context.Context, run func() error) func() error {
	ready := make(chan struct{})
	s.queueMu.Lock()
	ticket := s.queue.PushBack(ready)
	if ticket == s.queue.Front() {
		close(ready)
	}
	s.queueMu.Unlock()

	return func() error {
		defer func() {
			s.queueMu.Lock()
			defer s.queueMu.Unlock()
			// Only the current owner can wake the next waiter.
			if ticket == s.queue.Front() && ticket.Next() != nil {
				close(ticket.Next().Value.(chan struct{}))
			}
			s.queue.Remove(ticket)
		}()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ready:
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return run()
	}
}
