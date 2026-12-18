package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

const previewLimit = 8000

var (
	errRead    = errors.New("cannot preview file")
	errMissing = errors.New("no such file or directory")
	errDenied  = errors.New("permission denied")
)

func readFailure(err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errMissing
	case errors.Is(err, os.ErrPermission):
		return errDenied
	default:
		return errRead
	}
}

// ReadFileTool holds a root for one private, stable workspace.
type ReadFileTool struct{ root *os.Root }

func NewReadFileTool(workDir string) (*ReadFileTool, error) {
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return nil, errors.New("cannot open workspace")
	}
	return &ReadFileTool{root: root}, nil
}

func (t *ReadFileTool) Close() error { return t.root.Close() }

func (*ReadFileTool) Name() string { return "read_file" }

func (t *ReadFileTool) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: t.Name(), Description: "读取工作区内文本文件的前 8000 字节", InputSchema: map[string]any{
		"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"},
	}}
}

func validPath(path string) bool {
	// Check raw segments before cleaning, including Windows separators on Unix.
	p := strings.ReplaceAll(path, `\`, "/")
	if p == "" || strings.HasPrefix(p, "/") || filepath.VolumeName(path) != "" || len(p) >= 2 && p[1] == ':' {
		return false
	}
	for segment := range strings.SplitSeq(p, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}

func (t *ReadFileTool) Execute(ctx context.Context, raw json.RawMessage) (out string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var args map[string]json.RawMessage
	var path string
	if !utf8.Valid(raw) || json.Unmarshal(raw, &args) != nil || json.Unmarshal(args["path"], &path) != nil || !validPath(path) {
		return "", errRead
	}
	before, err := t.root.Stat(path)
	if err != nil {
		return "", readFailure(err)
	}
	if !before.Mode().IsRegular() {
		return "", errRead
	}
	f, err := t.root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", readFailure(err)
	}
	defer func() {
		if f.Close() != nil {
			out, err = "", errRead
		}
	}()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return "", errRead
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out, err = preview(f, info.Size())
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return out, err
}

func preview(src io.Reader, size int64) (string, error) {
	data, err := io.ReadAll(io.LimitReader(src, previewLimit+1))
	if err != nil {
		return "", errRead
	}
	if len(data) <= previewLimit {
		if !utf8.Valid(data) {
			return "", errRead
		}
		return string(data), nil
	}
	end := 0
	for end < previewLimit {
		tail := data[end:]
		if !utf8.FullRune(tail) {
			// At least two bytes are visible. Only a valid prefix of a
			// three- or four-byte rune can still need more bytes.
			width := 3
			if tail[0] >= 0xf0 {
				width = 4
			}
			if int64(end+width) > size {
				return "", errRead
			}
			break
		}
		r, n := utf8.DecodeRune(tail)
		if r == utf8.RuneError && n == 1 {
			return "", errRead
		}
		if end+n > previewLimit {
			break
		}
		end += n
	}
	return string(data[:end]) + "\n[已截断]", nil
}
