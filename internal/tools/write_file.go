package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

func stringDefinition(name, description string, keys ...string) schema.ToolDefinition {
	props := make(map[string]any, len(keys))
	for _, k := range keys {
		props[k] = map[string]any{"type": "string"}
	}
	return schema.ToolDefinition{Name: name, Description: description, InputSchema: map[string]any{"type": "object", "properties": props, "required": keys, "additionalProperties": false}}
}

// encoding/json silently replaces unpaired surrogates. Check escapes before
// decoding, after json.Valid has established their syntax and length.
func validStrings(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		u, _ := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		i += 4
		if u < 0xd800 || u > 0xdfff {
			continue
		}
		if u >= 0xdc00 || !bytes.HasPrefix(raw[i+1:], []byte(`\u`)) {
			return false
		}
		low, _ := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}

func stringFields(raw []byte, keys ...string) map[string]string {
	if !validStrings(raw) {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, _ := d.Token(); start != json.Delim('{') {
		return nil
	}
	fields := make(map[string]string, len(keys))
	for d.More() {
		key, _ := d.Token()
		k, ok := key.(string)
		if _, seen := fields[k]; !ok || seen || !slices.Contains(keys, k) {
			return nil
		}
		token, _ := d.Token()
		v, ok := token.(string)
		if !ok {
			return nil
		}
		fields[k] = v
	}
	if len(fields) != len(keys) {
		return nil
	}
	return fields
}

type writeRoot interface {
	Lstat(string) (os.FileInfo, error)
	MkdirAll(string, os.FileMode) error
	WriteFile(string, []byte, os.FileMode) error
	Close() error
}

type WriteFileTool struct{ root writeRoot }

func NewWriteFileTool(workDir string) (*WriteFileTool, error) {
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return nil, errors.New("cannot open write workspace")
	}
	return &WriteFileTool{root}, nil
}

func (t *WriteFileTool) Close() error { return t.root.Close() }

func (*WriteFileTool) Name() string { return "write_file" }

func (t *WriteFileTool) Definition() schema.ToolDefinition {
	return stringDefinition(t.Name(), "在独占工作区内完整写入文本", "path", "content")
}

// The caller owns a stable private directory. Check each component as a
// final component so Lstat never follows a previously unchecked link.
func writablePath(root interface {
	Lstat(string) (os.FileInfo, error)
}, path string, allowMissing bool) (os.FileInfo, bool) {
	if !validPath(path) || !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, "\\\x00") {
		return nil, false
	}
	for i := 0; i <= len(path); i++ {
		if i < len(path) && path[i] != '/' {
			continue
		}
		info, err := root.Lstat(path[:i])
		if err != nil {
			return nil, allowMissing && errors.Is(err, fs.ErrNotExist)
		}
		if i == len(path) {
			stat, ok := info.Sys().(*syscall.Stat_t)
			return info, info.Mode().IsRegular() && ok && stat.Nlink == 1
		}
		if !info.IsDir() {
			return nil, false
		}
	}
	return nil, false
}

func (t *WriteFileTool) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args := writeFields(raw)
	path := args["path"]
	if _, ok := writablePath(t.root, path, true); !ok {
		return "", errors.New("invalid write request")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if parent := filepath.Dir(path); parent != "." {
		if t.root.MkdirAll(parent, 0700) != nil {
			return "", errors.New("cannot create parent directory")
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	err := t.root.WriteFile(path, []byte(args["content"]), 0600)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", errors.New("cannot write file")
	}
	return path, nil
}

// WriteFilePath returns the exact target, or "" for malformed arguments.
// Use the same strict decoder as Execute, without normalizing aliases.
func WriteFilePath(raw json.RawMessage) string {
	return writeFields(raw)["path"]
}

func writeFields(raw json.RawMessage) map[string]string {
	return stringFields(raw, "path", "content")
}
