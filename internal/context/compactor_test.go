package session

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func TestCompactor(t *testing.T) {
	c := NewCompactor(3000, 6)
	if got := c.Compact(nil); got != nil {
		t.Fatal(got)
	}
	ascii := "START" + strings.Repeat("x", 3992) + "END"
	chinese := strings.Repeat("汉", 1000)
	for _, tc := range []struct {
		name, body    string
		keep, omitted int
	}{
		{"ASCII", ascii, 500, 3000},
		{"UTF8", chinese, 498, 2004},
		{"1000", ascii[:1000], 0, 0},
		{"1001", ascii[:1001], 500, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []schema.Message{{Role: schema.RoleUser, ToolCallID: "a", Content: tc.body}}
			got := NewCompactor(1000, 6).Compact(input)[0].Content
			want := tc.body
			if tc.omitted > 0 {
				want = fmt.Sprintf("%s\n\n...[内容过长，中间 %d 字节已被系统截断]...\n\n%s", tc.body[:tc.keep], tc.omitted, tc.body[len(tc.body)-tc.keep:])
			}
			if got != want || !utf8.ValidString(got) || input[0].Content != tc.body {
				t.Fatalf("unexpected result %q", got)
			}
		})
	}
	t.Run("threshold", func(t *testing.T) {
		calls := []schema.ToolCall{
			{ID: "a", Name: "x", Arguments: []byte("{}")},
			{ID: "b", Name: "查", Arguments: []byte("{ }")}}
		in := []schema.Message{
			{Role: schema.RoleAssistant, ToolCalls: calls},
			{Role: schema.RoleUser, ToolCallID: "a", Content: ascii[:2990]},
			{Role: schema.RoleUser, ToolCallID: "b"}}
		if n := EstimateBytes(in); n != 2999 {
			t.Fatal(n)
		}
		if got := c.Compact(in); &got[0] != &in[0] {
			t.Fatal("expected read-only fast path")
		}
		in[2].Content = "b"
		got := c.Compact(in)
		if EstimateBytes(in) != 3000 || &got[0] == &in[0] || got[1].Content == in[1].Content {
			t.Fatal("threshold did not trigger on a copy")
		}
	})
	t.Run("positions", func(t *testing.T) {
		long := ascii[:201]
		in := []schema.Message{
			{Role: schema.RoleSystem, Content: ascii},
			{Role: schema.RoleUser, Content: ascii},
			{Role: schema.RoleAssistant, Content: ascii[:200]},
			{Role: schema.RoleAssistant, Content: long, ToolCalls: []schema.ToolCall{
				{ID: "a", Name: "one", Arguments: []byte("{}")},
				{ID: "b", Name: "two", Arguments: []byte("[]")},
				{ID: "c", Name: "three", Arguments: []byte("1")}}},
			{Role: schema.RoleUser, ToolCallID: "a", Content: ascii[:200]},
			{Role: schema.RoleUser, ToolCallID: "b", Content: long},
			{Role: schema.RoleUser, ToolCallID: "c", Content: long},
			{Role: schema.RoleAssistant, Content: ascii},
			{Role: schema.RoleSystem, Content: ascii},
			{Role: schema.RoleUser, Content: ascii},
			{Role: schema.RoleAssistant},
			{Role: schema.RoleUser},
		}
		before := slices.Clone(in)
		got := c.Compact(in)
		if !reflect.DeepEqual(in, before) || !strings.Contains(got[3].Content, "折叠") || !strings.Contains(got[5].Content, "201") {
			t.Fatal("unexpected folding or mutated history")
		}
		before[3].Content = got[3].Content
		before[5].Content = got[5].Content
		if !reflect.DeepEqual(got, before) {
			t.Fatal("changed protected content or metadata")
		}
	})
}
