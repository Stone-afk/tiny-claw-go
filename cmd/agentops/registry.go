package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"

	session "github.com/stone/tiny-claw-go/internal/context"
	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/feishu"
	"github.com/stone/tiny-claw-go/internal/observability"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

type reload struct{ count *atomic.Int64 }

func (reload) Name() string { return "simulate_reload" }

func (r reload) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: r.Name(), Description: "模拟重载，只计数，不验证服务", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}
}

func (r reload) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.count.Add(1)
	return "已模拟重载，服务未验证", nil
}

type workspace struct {
	reader *tools.ReadFileTool
	editor *tools.EditFileTool
}

func (w workspace) Close() error { return errors.Join(w.reader.Close(), w.editor.Close()) }

func newEngine(s *session.Session, model provider.LLMProvider, name string, approvals *feishu.ApprovalManager, count *atomic.Int64) *engine.AgentEngine {
	open := func(dir string) (tools.Registry, io.Closer, error) {
		reader, err := tools.NewReadFileTool(dir)
		if err != nil {
			return nil, nil, err
		}
		editor, err := tools.NewEditFileTool(dir)
		if err != nil {
			return nil, nil, errors.Join(err, reader.Close())
		}
		registry := tools.NewRegistry()
		registry.Register(reader)
		registry.Register(editor)
		registry.Register(reload{count})
		registry.Use(approvals.AgentOps)
		return registry, workspace{reader, editor}, nil
	}
	agent := engine.NewWorkspaceEngine(observability.NewCostTracker(model, name, s), open, false, false)
	agent.RequireTrace = true
	return agent
}
