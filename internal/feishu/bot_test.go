package feishu

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type modelFunc func(context.Context, []schema.Message) (*schema.Message, error)

func (f modelFunc) Generate(ctx context.Context, h []schema.Message, _ []schema.ToolDefinition) (*schema.Message, error) {
	return f(ctx, h)
}

func event(id, text string) string {
	content, _ := json.Marshal(map[string]string{"text": text})
	return envelope(fmt.Sprintf(`{"message":{"chat_id":%q,"message_type":"text","content":%q}}`, id, content))
}
func envelope(body string) string {
	return `{"schema":"2.0","header":{"token":"test-token","event_type":"im.message.receive_v1"},"event":` + body + "}"
}
func post(b *Bot, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	b.ServeHTTP(w, httptest.NewRequest("POST", "/webhook/event", strings.NewReader(body)))
	return w
}

func newTestBot(t *testing.T, ctx context.Context, r tools.Registry, f modelFunc, send Sender) *Bot {
	t.Helper()
	b, err := NewBot(ctx, "test-token", "", time.Minute, engine.NewAgentEngine(f, r, "sample", false, false), send)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadAndRoute(t *testing.T) {
	err := WithSample(func(dir string, r tools.Registry) error {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			const a = "读 README.md"
			const b = "B \"引号\"\n第二行"
			gates := map[string]chan struct{}{a: make(chan struct{}), b: make(chan struct{})}
			entered := make(chan string, 2)
			model := func(ctx context.Context, h []schema.Message) (*schema.Message, error) {
				prompt := h[1].Content
				reply := &schema.Message{Role: schema.RoleAssistant}
				if len(h) == 2 {
					entered <- prompt
					select {
					case <-gates[prompt]:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
					if prompt == b {
						reply.Content = "阶段 " + prompt
					}
					reply.ToolCalls = []schema.ToolCall{{ID: "read", Name: "read_file", Arguments: []byte(`{"path":"README.md"}`)}}
				} else {
					if len(h) != 4 || h[3].ToolCallID != "read" {
						return nil, errors.New("missing observation")
					}
					reply.Content = prompt + " " + h[3].Content
				}
				return reply, nil
			}
			var mu sync.Mutex
			sent := map[string][]string{}
			bot, err := NewBot(ctx, "test-token", "", time.Minute, engine.NewAgentEngine(modelFunc(model), r, dir, false, false), func(_ context.Context, id, text string) error {
				mu.Lock()
				defer mu.Unlock()
				sent[id] = append(sent[id], text)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			defer bot.Wait()
			defer cancel()
			w := post(bot, `{"type":"url_verification","token":"test-token","challenge":"abc"}`)
			var response map[string]string
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["challenge"] != "abc" {
				t.Fatalf("challenge: %v", w)
			}
			for _, tc := range []struct{ id, prompt string }{{"chat_test_A", a}, {"chat_test_B", b}} {
				ack := make(chan int, 1)
				go func() { ack <- post(bot, event(tc.id, tc.prompt)).Code }()
				synctest.Wait()
				if len(ack) != 1 || <-ack != 200 || len(entered) != 1 || <-entered != tc.prompt || len(sent) != 0 {
					t.Fatal("expected HTTP ack and blocked model before any send", tc.id)
				}
			}
			close(gates[b])
			synctest.Wait()
			if len(sent["chat_test_B"]) != 4 || len(sent["chat_test_A"]) != 0 {
				t.Fatalf("before A released: %v", sent)
			}
			close(gates[a])
			bot.Wait()
			want := map[string][]string{"chat_test_A": {"开始 read_file", "read_file 成功", a + " demo-release=blue"}, "chat_test_B": {"阶段 " + b, "开始 read_file", "read_file 成功", b + " demo-release=blue"}}
			if !reflect.DeepEqual(sent, want) {
				t.Fatalf("sent %#v", sent)
			}
			t.Logf("sent %#v", sent)
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRejectedEvents(t *testing.T) {
	var runs, sends atomic.Int32
	bot := newTestBot(t, t.Context(), tools.NewRegistry(), func(context.Context, []schema.Message) (*schema.Message, error) {
		runs.Add(1)
		return &schema.Message{Role: schema.RoleAssistant, Content: "unexpected"}, nil
	}, func(context.Context, string, string) error { sends.Add(1); return nil })
	valid := event("A", "hello")
	for name, body := range map[string]string{
		"empty": "", "null": envelope("null"), "missing message": envelope("{}"), "no chat": strings.Replace(valid, `"chat_id":"A",`, "", 1),
		"blank chat": event(" ", "hello"), "blank text": event("A", " \n"), "image": strings.Replace(valid, `"text"`, `"image"`, 1),
		"bad content":     envelope(`{"message":{"chat_id":"A","message_type":"text","content":"{"}}`),
		"missing content": envelope(`{"message":{"chat_id":"A","message_type":"text"}}`),
		"missing type":    strings.Replace(valid, `"message_type":"text",`, "", 1),
		"wrong token":     strings.Replace(valid, "test-token", "other", 1),
		"bad challenge":   `{"type":"url_verification","token":"other","challenge":"abc"}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := post(bot, body)
			bot.Wait()
			if name == "bad challenge" && w.Code == 200 {
				t.Fatal("accepted invalid challenge")
			}
			if runs.Load() != 0 || sends.Load() != 0 {
				t.Fatal("unexpected work")
			}
		})
	}
}

func TestTaskLifetime(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{{"cancel", context.Canceled}, {"timeout", context.DeadlineExceeded}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				started := make(chan struct{})
				exited := make(chan error, 1)
				bot := newTestBot(t, ctx, tools.NewRegistry(), func(ctx context.Context, _ []schema.Message) (*schema.Message, error) {
					close(started)
					<-ctx.Done()
					exited <- ctx.Err()
					return nil, ctx.Err()
				}, func(context.Context, string, string) error { t.Error("unexpected send"); return nil })
				defer bot.Wait()
				defer cancel()
				post(bot, event("A", "hello"))
				synctest.Wait()
				select {
				case <-started:
				default:
					t.Fatal("task never started")
				}
				if len(exited) != 0 {
					t.Fatal("task stopped with HTTP callback")
				}
				if tc.want == context.Canceled {
					cancel()
				} else {
					time.Sleep(time.Minute)
				}
				synctest.Wait()
				if len(exited) != 1 || <-exited != tc.want {
					t.Fatal("wrong exit reason")
				}
			})
		})
	}
}

func TestDeliveryFailure(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	bot := newTestBot(t, t.Context(), tools.NewRegistry(), func(context.Context, []schema.Message) (*schema.Message, error) {
		return &schema.Message{Role: schema.RoleAssistant, Content: "private-answer"}, nil
	}, func(context.Context, string, string) error { return errors.New("private-error") })
	post(bot, event("A", "private-input"))
	bot.Wait()
	if !strings.Contains(logs.String(), "delivery failed stage=message") || strings.Contains(logs.String(), "run failed") || strings.Contains(logs.String(), "private") || strings.Contains(logs.String(), "test-token") {
		t.Fatalf("logs %q", logs.String())
	}
}

func signedRequest(t *testing.T, key, payload string) *http.Request {
	t.Helper()
	digest := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(digest[:])
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(payload)
	padding := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(padding)}, padding)...)
	data := make([]byte, aes.BlockSize+len(plain))
	cipher.NewCBCEncrypter(block, data[:aes.BlockSize]).CryptBlocks(data[aes.BlockSize:], plain)
	body := fmt.Sprintf(`{"encrypt":%q}`, base64.StdEncoding.EncodeToString(data))

	req := httptest.NewRequest("POST", "/webhook/event", strings.NewReader(body))
	req.Header.Set(larkevent.EventRequestTimestamp, "123")
	req.Header.Set(larkevent.EventRequestNonce, "nonce")
	req.Header.Set(larkevent.EventSignature, larkevent.Signature("123", "nonce", key, body))
	return req
}

func TestEncryptedCallback(t *testing.T) {
	const key = "test-key"
	var runs, sends atomic.Int32
	model := modelFunc(func(context.Context, []schema.Message) (*schema.Message, error) {
		runs.Add(1)
		return &schema.Message{Role: schema.RoleAssistant, Content: "done"}, nil
	})
	bot, err := NewBot(t.Context(), "test-token", key, time.Minute, engine.NewAgentEngine(model, tools.NewRegistry(), "sample", false, false), func(context.Context, string, string) error { sends.Add(1); return nil })
	if err != nil {
		t.Fatal(err)
	}
	post(bot, event("A", "hello"))
	unsigned := signedRequest(t, key, event("A", "hello"))
	unsigned.Header.Del(larkevent.EventSignature)
	bot.ServeHTTP(httptest.NewRecorder(), unsigned)
	bot.Wait()
	if runs.Load() != 0 || sends.Load() != 0 {
		t.Fatal("accepted unsigned or plaintext event")
	}
	req := signedRequest(t, key, event("A", "hello"))
	w := httptest.NewRecorder()
	bot.ServeHTTP(w, req)
	bot.Wait()
	if w.Code != 200 || runs.Load() != 1 || sends.Load() != 1 {
		t.Fatalf("signed event status=%d runs=%d sends=%d", w.Code, runs.Load(), sends.Load())
	}
}

func TestCallbackEncoding(t *testing.T) {
	for _, tc := range []struct{ name, key string }{{"plain", ""}, {"signed", "test-key"}} {
		t.Run(tc.name, func(t *testing.T) {
			var runs, sends atomic.Int32
			model := modelFunc(func(_ context.Context, h []schema.Message) (*schema.Message, error) {
				runs.Add(1)
				return &schema.Message{Role: schema.RoleAssistant, Content: h[1].Content}, nil
			})
			bot, err := NewBot(t.Context(), "test-token", tc.key, time.Minute, engine.NewAgentEngine(model, tools.NewRegistry(), "sample", false, false), func(_ context.Context, id, text string) error {
				sends.Add(1)
				if id != "A�" || text != "B�" {
					t.Error("changed chat ID or message")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			deliver := func(body string) {
				if tc.key == "" {
					post(bot, body)
				} else {
					bot.ServeHTTP(httptest.NewRecorder(), signedRequest(t, tc.key, body))
				}
				bot.Wait()
			}
			for _, body := range []string{event("A", "marker"), event("marker", "B")} {
				deliver(strings.Replace(body, "marker", "蓝"[:2], 1))
				if runs.Load() != 0 || sends.Load() != 0 {
					t.Fatal("malformed input started work")
				}
			}
			deliver(event("A�", "B�"))
			if runs.Load() != 1 || sends.Load() != 1 {
				t.Fatal("rejected valid replacement character")
			}
		})
	}
}

func TestChallengeJSONResponse(t *testing.T) {
	const value = "line\n\t\x00\\\"<>&"
	for _, mode := range []struct{ name, key string }{{"plain", ""}, {"signed", "test-key"}} {
		t.Run(mode.name, func(t *testing.T) {
			model := modelFunc(func(context.Context, []schema.Message) (*schema.Message, error) {
				t.Error("verification started a task")
				return nil, errors.New("unexpected task")
			})
			bot, err := NewBot(t.Context(), "test-token", mode.key, time.Minute,
				engine.NewAgentEngine(model, tools.NewRegistry(), "sample", false, false),
				func(context.Context, string, string) error { t.Error("unexpected delivery"); return nil })
			if err != nil {
				t.Fatal(err)
			}
			defer bot.Wait()
			verify := func(body string) *httptest.ResponseRecorder {
				if mode.key == "" {
					return post(bot, body)
				}
				w := httptest.NewRecorder()
				bot.ServeHTTP(w, signedRequest(t, mode.key, body))
				return w
			}
			const prefix = `{"type":"url_verification","token":"test-token"`
			for _, suffix := range []string{`}`, `,"challenge":null}`, `,"challenge":1}`, `,"challenge":"A","challenge":"B"}`} {
				if verify(prefix+suffix).Code == 200 {
					t.Error("accepted invalid challenge", suffix)
				}
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			w := verify(prefix + `,"challenge":` + string(encoded) + "}")
			var got map[string]string
			if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got) != 1 || got["challenge"] != value {
				t.Fatalf("unexpected challenge response: %d %q", w.Code, w.Body.String())
			}
		})
	}
}

func TestChatSessions(t *testing.T) {
	dirs := map[string]string{"A": t.TempDir(), "B": t.TempDir()}
	for id, dir := range dirs {
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("rules-"+id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		var mu sync.Mutex
		sent := map[string][]string{}
		model := modelFunc(func(ctx context.Context, h []schema.Message) (*schema.Message, error) {
			q := h[len(h)-1].Content
			if q == "A1" {
				<-gate
			}
			id := q[:1]
			if !strings.HasSuffix(h[0].Content, "rules-"+id) || (q[1:] == "1" && len(h) != 2) || (q[1:] == "2" && (len(h) != 4 || h[1].Content != id+"1" || h[2].Content != id+"1!")) {
				t.Errorf("history %v", h)
			}
			return &schema.Message{Role: schema.RoleAssistant, Content: q + "!"}, nil
		})
		agent := engine.NewWorkspaceEngine(model, func(dir string) (tools.Registry, io.Closer, error) { return tools.NewRegistry(), nil, nil }, false, false)
		bot, err := NewBotForWorkspaces(t.Context(), "test-token", "", time.Minute, agent, func(_ context.Context, id, text string) error {
			mu.Lock()
			defer mu.Unlock()
			sent[id] = append(sent[id], text)
			return nil
		}, dirs)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{"A1", "A2", "B1", "B2", "X1"} {
			if post(bot, event(q[:1], q)).Code != 200 {
				t.Error("no acknowledgement")
			}
		}
		synctest.Wait()
		if len(sent["A"]) != 0 || !reflect.DeepEqual(sent["B"], []string{"B1!", "B2!"}) {
			t.Error(sent)
		}
		close(gate)
		bot.Wait()
		if !reflect.DeepEqual(sent, map[string][]string{"A": {"A1!", "A2!"}, "B": {"B1!", "B2!"}}) {
			t.Error(sent)
		}
	})
}

func TestTimeoutWhileQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		var seen []string
		bot := newTestBot(t, t.Context(), tools.NewRegistry(), func(_ context.Context, h []schema.Message) (*schema.Message, error) {
			q := h[len(h)-1].Content
			seen = append(seen, q)
			if q == "first" {
				<-gate
			}
			for _, msg := range h {
				if msg.Content == "expired" {
					t.Error("expired request entered history")
				}
			}
			return &schema.Message{Role: schema.RoleAssistant, Content: "ok"}, nil
		}, func(context.Context, string, string) error { return nil })
		post(bot, event("A", "first"))
		synctest.Wait()
		post(bot, event("A", "expired"))
		time.Sleep(time.Minute)
		synctest.Wait()
		post(bot, event("A", "last"))
		synctest.Wait()
		if len(seen) != 1 {
			t.Error(seen)
		}
		close(gate)
		bot.Wait()
		if !reflect.DeepEqual(seen, []string{"first", "last"}) {
			t.Error(seen)
		}
	})
}

func decisionEvent(chat, user, command string) string {
	return strings.Replace(event(chat, command), `"message":`, fmt.Sprintf(`"sender":{"sender_type":"user","sender_id":{"open_id":%q}},"message":`, user), 1)
}

func invalidDecisions(b *Bot, id string) {
	command := "approve " + id
	valid := decisionEvent("a", "owner", command)
	for _, body := range []string{
		strings.Replace(valid, "test-token", "wrong", 1),
		strings.Replace(valid, `"user"`, `"app"`, 1),
		event("a", command),
		decisionEvent("a", "", command),
		decisionEvent("b", "owner", command),
		decisionEvent("a", "other", command),
		decisionEvent("a", "owner", "reject"),
		decisionEvent("a", "owner", "reject unknown"),
		decisionEvent("a", "owner", command+" extra"),
	} {
		post(b, body)
	}
}

func TestSessionFactory(t *testing.T) {
	dir := t.TempDir()
	var bound *session.Session
	factory := func(s *session.Session) *engine.AgentEngine {
		bound = s
		return engine.NewAgentEngine(modelFunc(func(ctx context.Context, h []schema.Message) (*schema.Message, error) {
			if h[1].Content != "分析\"502\"" {
				t.Error(h)
			}
			return &schema.Message{Role: schema.RoleAssistant, Content: "ok"}, nil
		}), tools.NewRegistry(), dir, false, false)
	}
	b, err := NewAgentOpsBot(t.Context(), "test-token", "", time.Minute, factory, func(context.Context, string, string) error { return nil }, map[string]string{"a": dir}, NewApprovalManager("owner", time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{event("a", "missing"), decisionEvent("x", "user", "unknown"), decisionEvent("a", "owner", "approve bad extra"), decisionEvent("a", "user", "REJECT bad"), decisionEvent("a", "user", "分析\"502\"")} {
		post(b, body)
	}
	b.Wait()
	if bound == nil || bound.ID != "a" || bound.WorkDir != dir || len(bound.GetWorkingMemory(20)) != 2 {
		t.Fatal("incorrect session routing")
	}
}
