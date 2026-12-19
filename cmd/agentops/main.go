package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	im "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/feishu"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
)

type config struct {
	appID, secret, token, key, owner string
	dirs                             map[string]string
	model                            string
	newModel                         func() provider.LLMProvider
}

func loadConfig() (config, error) {
	var c config
	for key, dest := range map[string]*string{
		"FEISHU_APP_ID":           &c.appID,
		"FEISHU_APP_SECRET":       &c.secret,
		"FEISHU_VERIFY_TOKEN":     &c.token,
		"FEISHU_APPROVER_OPEN_ID": &c.owner,
	} {
		*dest = strings.TrimSpace(os.Getenv(key))
		if *dest == "" {
			return config{}, fmt.Errorf("%s is required", key)
		}
	}
	c.key = os.Getenv("FEISHU_ENCRYPT_KEY")
	if c.key != "" && strings.TrimSpace(c.key) == "" {
		return config{}, errors.New("invalid FEISHU_ENCRYPT_KEY")
	}
	var err error
	c.model, c.newModel, err = provider.FromEnv()
	if err != nil {
		return config{}, err
	}
	c.dirs, err = workspaces(os.Getenv("AGENTOPS_WORKSPACES"))
	if err != nil {
		return config{}, err
	}
	return c, nil
}

func workspaces(raw string) (map[string]string, error) {
	invalid := errors.New("AGENTOPS_WORKSPACES requires independent existing chat directories")
	d := json.NewDecoder(strings.NewReader(raw))
	if start, _ := d.Token(); start != json.Delim('{') || !json.Valid([]byte(raw)) {
		return nil, invalid
	}
	dirs := map[string]string{}
	for d.More() {
		k, _ := d.Token()
		chat := k.(string)
		var path string
		if strings.TrimSpace(chat) == "" || dirs[chat] != "" || d.Decode(&path) != nil || strings.TrimSpace(path) == "" {
			return nil, invalid
		}
		dir, err := filepath.Abs(path)
		if err != nil {
			return nil, invalid
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, invalid
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return nil, invalid
		}
		for _, other := range dirs {
			if within(dir, other) || within(other, dir) {
				return nil, invalid
			}
		}
		dirs[chat] = dir
	}
	if len(dirs) == 0 {
		return nil, invalid
	}
	for _, dir := range dirs {
		if err := observability.CheckWorkspace(dir); err != nil {
			return nil, fmt.Errorf("AGENTOPS_WORKSPACES: %w", err)
		}
	}
	return dirs, nil
}

func within(root, path string) bool {
	// A case-insensitive filesystem can give one directory multiple spellings.
	info, err := os.Stat(root)
	if err != nil {
		return true
	}
	for {
		current, err := os.Stat(path)
		if err != nil || os.SameFile(info, current) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

func sdkSender(id, secret string, transport larkcore.HttpClient) feishu.Sender {
	client := lark.NewClient(id, secret, lark.WithHttpClient(transport), lark.WithLogger(feishu.QuietLogger{}))
	return func(ctx context.Context, chat, text string) error {
		content, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			return err
		}
		body := im.NewCreateMessageReqBodyBuilder().ReceiveId(chat).MsgType("text").Content(string(content)).Build()
		req := im.NewCreateMessageReqBuilder().ReceiveIdType("chat_id").Body(body).Build()
		resp, err := client.Im.Message.Create(ctx, req)
		if err != nil || resp == nil || !resp.Success() ||
			resp.Data == nil || resp.Data.MessageId == nil || strings.TrimSpace(*resp.Data.MessageId) == "" {
			return errors.New("Feishu message delivery failed")
		}
		return nil
	}
}

func main() {
	c, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	approvals := feishu.NewApprovalManager(c.owner, 2*time.Minute)
	model := c.newModel()
	counts := map[string]*atomic.Int64{}
	for chat := range c.dirs {
		counts[chat] = new(atomic.Int64)
	}
	factory := func(s *session.Session) *engine.AgentEngine {
		return newEngine(s, model, c.model, approvals, counts[s.ID])
	}
	send := sdkSender(c.appID, c.secret, &http.Client{Timeout: 10 * time.Second})
	bot, err := feishu.NewAgentOpsBot(ctx, c.token, c.key, 10*time.Minute, factory, send, c.dirs, approvals)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: ":48080", Handler: bot, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Drain callbacks before joining tasks so no new WaitGroup additions race Wait.
		if err := server.Shutdown(context.Background()); err != nil {
			log.Print("AgentOps shutdown failed")
		}
	}()
	err = server.ListenAndServe()
	stop()
	<-stopped
	bot.Wait()
	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
