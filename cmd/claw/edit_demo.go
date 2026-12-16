package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const (
	portsFile     = "demo/ports.ini"
	initialPorts  = "[web]\r\n    port = 8080\r\n[admin]\r\n    port = 8080\r\n"
	expectedPorts = "[web]\r\n    port = 8081\r\n[admin]\r\n    port = 8080\r\n"
)

func runEdit(ctx context.Context, fs demoFS, r tools.Registry, dst io.Writer) error {
	output, err := editAndRead(ctx, fs, r)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if n, err := io.WriteString(dst, output); err != nil || n != len(output) {
		return errors.New("输出编辑结果失败")
	}
	return nil
}

func editAndRead(ctx context.Context, fs demoFS, r tools.Registry) (output string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, err := fs.mkdir()
	if err != nil {
		return "", errors.New("创建演示目录失败")
	}
	defer func() {
		if fs.remove(dir) != nil {
			err = errors.Join(err, errors.New("删除演示目录失败"))
		}
	}()
	closeRoot := func(c io.Closer) {
		if fs.closeRoot(c) != nil {
			err = errors.Join(err, errors.New("关闭演示目录失败"))
		}
	}
	reader, err := fs.open(dir)
	if err != nil {
		return "", errors.New("打开读目录失败")
	}
	defer closeRoot(reader)
	writer, err := tools.NewWriteFileTool(dir)
	if err != nil {
		return "", err
	}
	defer closeRoot(writer)
	editor, err := tools.NewEditFileTool(dir)
	if err != nil {
		return "", err
	}
	defer closeRoot(editor)
	bash, err := tools.NewBashTool(dir)
	if err != nil {
		return "", err
	}
	for _, tool := range []tools.BaseTool{reader, writer, bash, editor} {
		r.Register(tool)
	}

	steps := []struct {
		id, name      string
		args          map[string]string
		want, failure string
	}{
		{"W", "write_file", map[string]string{"content": initialPorts}, portsFile, "写入核对失败"},
		{"E", "edit_file", map[string]string{"old_text": "[web]\nport = 8080", "new_text": "[web]\r\n    port = 8081"}, portsFile, "编辑核对失败"},
		{"R", "read_file", map[string]string{}, expectedPorts, "已编辑，读回未验证"},
	}
	for _, step := range steps {
		if ctx.Err() != nil {
			return "", errors.Join(errors.New(step.failure), ctx.Err())
		}
		step.args["path"] = portsFile
		raw, _ := json.Marshal(step.args)
		result := r.Execute(ctx, schema.ToolCall{ID: step.id, Name: step.name, Arguments: raw})
		if result.IsError || result.ToolCallID != step.id || result.Output != step.want {
			return "", errors.New(step.failure)
		}
		output = result.Output
	}
	return output, nil
}
