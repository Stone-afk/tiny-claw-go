package feishu

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/core/httpserverext"
	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	im "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
)

// Sender sends plain text to a chat ID. Implementations must support concurrent
// calls and honor cancellation.
type Sender func(ctx context.Context, chatID, text string) error

type Bot struct {
	http.Handler
	tasks sync.WaitGroup
}

// Wait joins outstanding tasks after the caller has stopped serving callbacks.
func (b *Bot) Wait() { b.tasks.Wait() }

func NewBot(service context.Context, token, encryptKey string, timeout time.Duration, agent *engine.AgentEngine, send Sender) (*Bot, error) {
	return newBot(service, token, encryptKey, timeout, agent, nil, send, nil, nil)
}

// NewBotForWorkspaces accepts only chats in the trusted directory mapping.
func NewBotForWorkspaces(service context.Context, token, encryptKey string, timeout time.Duration, agent *engine.AgentEngine, send Sender, dirs map[string]string) (*Bot, error) {
	if len(dirs) == 0 {
		return nil, errors.New("missing chat workspaces")
	}
	return newBot(service, token, encryptKey, timeout, agent, nil, send, maps.Clone(dirs), nil)
}

// NewApprovalBot routes verified decisions to the manager installed in the
// workspace registry factory. Ordinary messages retain their session queue.
func NewApprovalBot(service context.Context, token, encryptKey string, timeout time.Duration, agent *engine.AgentEngine, send Sender, dirs map[string]string, approvals *ApprovalManager) (*Bot, error) {
	if len(dirs) == 0 || !approvals.valid() {
		return nil, errors.New("invalid approval configuration")
	}
	return newBot(service, token, encryptKey, timeout, agent, nil, send, maps.Clone(dirs), approvals)
}

func (m *ApprovalManager) route(chat, text string, sender *im.EventSender) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 || (!strings.EqualFold(fields[0], "approve") && !strings.EqualFold(fields[0], "reject")) {
		return false
	}
	// Even malformed control messages must never become model input.
	if len(fields) == 2 && (fields[0] == "approve" || fields[0] == "reject") && sender != nil && sender.SenderType != nil && *sender.SenderType == "user" && sender.SenderId != nil && sender.SenderId.OpenId != nil {
		m.Resolve(fields[1], chat, *sender.SenderId.OpenId, fields[0] == "approve")
	}
	return true
}

// EngineFactory binds a lightweight engine to the session's ledger before enqueue.
type EngineFactory func(*session.Session) *engine.AgentEngine

func NewAgentOpsBot(service context.Context, token, encryptKey string, timeout time.Duration, factory EngineFactory, send Sender, dirs map[string]string, approvals *ApprovalManager) (*Bot, error) {
	if len(dirs) == 0 || !approvals.valid() || factory == nil {
		return nil, errors.New("invalid AgentOps configuration")
	}
	return newBot(service, token, encryptKey, timeout, nil, factory, send, maps.Clone(dirs), approvals)
}

func newBot(service context.Context, token, encryptKey string, timeout time.Duration, agent *engine.AgentEngine, factory EngineFactory, send Sender, dirs map[string]string, approvals *ApprovalManager) (*Bot, error) {
	if strings.TrimSpace(token) == "" || timeout <= 0 || (agent == nil && factory == nil) || send == nil || service == nil {
		return nil, errors.New("invalid Feishu configuration")
	}
	b := &Bot{}
	var sessions session.SessionManager
	var sequence atomic.Uint64
	events := dispatcher.NewEventDispatcher(token, encryptKey)
	events.OnP2MessageReceiveV1(func(_ context.Context, e *im.P2MessageReceiveV1) error {
		// The SDK checks the verification token for challenges only.
		if e == nil || e.EventV2Base == nil || e.EventV2Base.Header == nil || subtle.ConstantTimeCompare([]byte(e.EventV2Base.Header.Token), []byte(token)) != 1 {
			return errors.New("invalid event token")
		}
		if e.Schema != "2.0" || e.Event == nil || e.Event.Message == nil || service.Err() != nil {
			return nil
		}
		m := e.Event.Message
		if m.ChatId == nil || strings.TrimSpace(*m.ChatId) == "" || m.MessageType == nil || *m.MessageType != "text" || m.Content == nil {
			return nil
		}
		var content struct {
			Text string `json:"text"`
		}
		nested := []byte(*m.Content)
		if !validPayload(nested) || json.Unmarshal(nested, &content) != nil || strings.TrimSpace(content.Text) == "" {
			return nil
		}
		if factory != nil {
			sender := e.Event.Sender
			if sender == nil || sender.SenderType == nil || *sender.SenderType != "user" || sender.SenderId == nil || sender.SenderId.OpenId == nil || strings.TrimSpace(*sender.SenderId.OpenId) == "" {
				return nil
			}
		}
		var dir string
		if agent != nil {
			dir = agent.DefaultDir()
		}
		if dirs != nil {
			dir = dirs[*m.ChatId]
			if dir == "" {
				return nil
			}
		}
		if approvals != nil && approvals.route(*m.ChatId, content.Text, e.Event.Sender) {
			return nil
		}
		s := sessions.GetOrCreate(*m.ChatId, dir)
		reporter := &FeishuReporter{chatID: *m.ChatId, send: send, runID: sequence.Add(1)}
		ctx, cancel := context.WithTimeout(service, timeout)
		if approvals != nil {
			ctx = context.WithValue(ctx, approvals, reporter)
		}
		runner := agent
		if factory != nil {
			runner = factory(s)
		}
		if runner == nil {
			cancel()
			return errors.New("missing session engine")
		}
		var progress engine.Reporter = reporter
		if factory != nil {
			progress = &opsReporter{FeishuReporter: reporter}
		}
		run := runner.Enqueue(ctx, s, content.Text, progress)
		b.tasks.Go(func() {
			defer cancel()
			if err := run(); err != nil {
				log.Printf("feishu run failed run=%d error=%T context=%v", reporter.runID, err, ctx.Err())
			}
		})
		return nil
	})
	mux := http.NewServeMux()
	handle := httpserverext.NewEventHandlerFunc(events, larkevent.WithLogger(QuietLogger{}))
	mux.HandleFunc("POST /webhook/event", func(w http.ResponseWriter, r *http.Request) {
		// encoding/json silently replaces malformed UTF-8. Validate the exact
		// payload before dispatch, keeping the signed envelope intact for the SDK.
		raw, err := io.ReadAll(r.Body)
		if err != nil || !validPayload(raw) {
			http.Error(w, "invalid event", http.StatusBadRequest)
			return
		}
		plain := raw
		if encryptKey != "" {
			plain = decryptEvent(raw, encryptKey)
			if !validPayload(plain) {
				http.Error(w, "invalid event", http.StatusBadRequest)
				return
			}
		}
		var request struct {
			Type      larkevent.ReqType `json:"type"`
			Challenge *string           `json:"challenge"`
		}
		if json.Unmarshal(plain, &request) != nil {
			http.Error(w, "invalid event", http.StatusBadRequest)
			return
		}
		if request.Type == larkevent.ReqTypeChallenge {
			// SDK v3.5.3 interpolates the decoded challenge into JSON. Let the
			// dispatcher authenticate the original request, but encode the reply here.
			resp := events.Handle(r.Context(), &larkevent.EventReq{
				Header: r.Header, Body: raw, RequestURI: r.RequestURI,
			})
			if resp.StatusCode != http.StatusOK || request.Challenge == nil {
				http.Error(w, "invalid challenge", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"challenge": *request.Challenge})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		handle(w, r)
	})
	b.Handler = http.MaxBytesHandler(mux, 1<<20)
	return b, nil
}

// EventDecrypt can panic when malformed plaintext has reversed brace
// boundaries. This preflight runs outside the dispatcher's own recovery.
func decryptEvent(raw []byte, key string) (plain []byte) {
	var envelope larkevent.EventEncryptMsg
	if json.Unmarshal(raw, &envelope) != nil || envelope.Encrypt == "" {
		return nil
	}
	defer func() {
		if recover() != nil {
			plain = nil
		}
	}()
	plain, err := larkevent.EventDecrypt(envelope.Encrypt, key)
	if err != nil {
		return nil
	}
	return plain
}

// QuietLogger suppresses SDK diagnostics containing raw events or credentials.
type QuietLogger struct{}

func (QuietLogger) Debug(context.Context, ...any) {}
func (QuietLogger) Info(context.Context, ...any)  {}
func (QuietLogger) Warn(context.Context, ...any)  {}
func (QuietLogger) Error(context.Context, ...any) {}

type FeishuReporter struct {
	runID  uint64
	chatID string
	send   Sender
}

func (r *FeishuReporter) report(ctx context.Context, stage, text string) {
	if err := r.notify(ctx, text); err != nil {
		log.Printf("feishu delivery failed stage=%s run=%d error=%T", stage, r.runID, err)
	}
}
func (r *FeishuReporter) OnThinking(ctx context.Context) { r.report(ctx, "thinking", "正在规划") }
func (r *FeishuReporter) OnToolCall(ctx context.Context, name, args string) {
	r.report(ctx, "call", "开始 "+name)
}
func (r *FeishuReporter) OnToolResult(ctx context.Context, name, result string, failed bool) {
	if failed {
		r.report(ctx, "result", name+" 失败")
		return
	}
	r.report(ctx, "result", name+" 成功")
}
func (r *FeishuReporter) OnMessage(ctx context.Context, text string) { r.report(ctx, "message", text) }

func (r *FeishuReporter) notify(ctx context.Context, text string) error {
	return r.send(ctx, r.chatID, text)
}

// Only reads can overlap. Effect outcomes come from the registry, never
// from the model's description of what it intended to do.
type opsReporter struct {
	*FeishuReporter
	edit, reload string
}

func (r *opsReporter) OnToolResult(ctx context.Context, name, result string, failed bool) {
	switch name {
	case "edit_file":
		if !failed {
			r.edit = "文件已改"
		} else if r.edit == "" {
			r.edit = "文件未改"
		}
	case "simulate_reload":
		if !failed {
			r.reload = "已模拟重载"
		} else if r.reload != "已模拟重载" {
			r.reload = "未执行重载"
			if result == "approval rejected" {
				r.reload = "重载被拒"
			}
		}
	}
	r.FeishuReporter.OnToolResult(ctx, name, result, failed)
}
func (r *opsReporter) OnMessage(ctx context.Context, text string) {
	if r.edit != "" || r.reload != "" {
		text = strings.Trim(r.edit+"、"+r.reload, "、") + "、服务未验证"
	}
	r.FeishuReporter.OnMessage(ctx, text)
}
