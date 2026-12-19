package session

import (
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestSessionManager(t *testing.T) {
	var m, other SessionManager
	var wg sync.WaitGroup
	var got [32]*Session
	for i := range got {
		wg.Go(func() { got[i] = m.GetOrCreate("a", fmt.Sprint(i)) })
	}
	wg.Wait()
	s := got[0]
	for _, v := range got {
		if v != s {
			t.Fatal("duplicate session")
		}
	}
	if m.GetOrCreate("a", "changed") != s || s.WorkDir == "changed" || s.ID != "a" || other.GetOrCreate("a", "") == s {
		t.Fatal("binding changed")
	}
	s.Append()
	if s.CreatedAt.IsZero() || s.LastUpdated() != s.CreatedAt {
		t.Fatal("initial timestamps")
	}
	for i := range got {
		wg.Go(func() {
			msg := schema.Message{Content: fmt.Sprint(i)}
			s.Append(msg, msg)
			h := s.GetWorkingMemory(0)
			if len(h)%2 != 0 {
				t.Error("partial batch")
				return
			}
			for j := 0; j < len(h); j += 2 {
				if h[j].Content != h[j+1].Content {
					t.Error("partial batch")
				}
			}
			if s.LastUpdated().Before(s.CreatedAt) {
				t.Error("timestamp")
			}
		})
	}
	wg.Wait()
	if len(s.GetWorkingMemory(0)) != 64 || !s.LastUpdated().After(s.CreatedAt) {
		t.Fatal("lost updates")
	}
}

func TestWorkingMemoryBoundary(t *testing.T) {
	var s Session
	if len(s.GetWorkingMemory(6)) != 0 {
		t.Fatal("nonempty")
	}
	h := make([]schema.Message, 12)
	for i := range h {
		h[i] = schema.Message{Role: schema.RoleUser, Content: fmt.Sprint(i)}
	}
	s.Append(h...)
	if !reflect.DeepEqual(s.GetWorkingMemory(6), h[6:]) {
		t.Fatal("12 to 6")
	}
	result := func(id string) schema.Message { return schema.Message{Role: schema.RoleUser, ToolCallID: id} }
	group := []schema.Message{result("old"), h[1], {Role: schema.RoleAssistant, ToolCalls: []schema.ToolCall{{ID: "a"}, {ID: "b"}, {ID: "c"}}}, result("a"), result("b"), result("c"), h[2]}
	var q Session
	q.Append(group...)
	for limit, start := range map[int]int{-1: 0, 0: 0, 7: 0, 8: 0, 6: 1, 5: 2, 4: 6, 3: 6, 2: 6, 1: 6} {
		got := q.GetWorkingMemory(limit)
		if !reflect.DeepEqual(got, group[start:]) {
			t.Fatalf("%d: %v", limit, got)
		}
		got[0] = schema.Message{}
		if !reflect.DeepEqual(q.GetWorkingMemory(0), group) {
			t.Fatal("history mutated")
		}
	}
	q.Append(result("x"), result("y"))
	if len(q.GetWorkingMemory(2)) != 0 {
		t.Fatal("all orphans")
	}
}

func TestConcurrentUsageSnapshots(t *testing.T) {
	var m SessionManager
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b"} {
		s := m.GetOrCreate(id, "")
		for range 8 {
			wg.Go(func() {
				for range 100 {
					s.RecordUsage(schema.Usage{PromptTokens: 1, CompletionTokens: 3}, 0.25, true)
					got := s.UsageSnapshot()
					if got.CompletionTokens != 3*got.PromptTokens || got.CNY != float64(got.PromptTokens)/4 {
						t.Errorf("inconsistent snapshot %+v", got)
						return
					}
					got.PromptTokens = 0
				}
			})
		}
	}
	wg.Wait()
	for _, id := range []string{"a", "b"} {
		if got := m.GetOrCreate(id, "").UsageSnapshot(); got.PromptTokens != 800 || got.CompletionTokens != 2400 || got.CNY != 200 {
			t.Fatal(got)
		}
	}
}
