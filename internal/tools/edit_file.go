package tools

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/stone/tiny-claw-go/internal/schema"
)

var (
	errEdit      = errors.New("cannot edit file")
	errAmbiguous = errors.New("ambiguous edit")
	errNoMatch   = errors.New("edit target not found")
)

type editRoot interface {
	Lstat(string) (os.FileInfo, error)
	OpenFile(string, int, os.FileMode) (*os.File, error)
	Remove(string) error
	Rename(string, string) error
	Close() error
}

type EditFileTool struct{ root editRoot }

func NewEditFileTool(workDir string) (*EditFileTool, error) {
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return nil, errEdit
	}
	return &EditFileTool{root}, nil
}

func (t *EditFileTool) Close() error { return t.root.Close() }
func (*EditFileTool) Name() string   { return "edit_file" }
func (t *EditFileTool) Definition() schema.ToolDefinition {
	return stringDefinition(t.Name(), "替换文件中唯一的旧片段，空替换表示删除", "path", "old_text", "new_text")
}

func (t *EditFileTool) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	args := stringFields(raw, "path", "old_text", "new_text")
	name := args["path"]
	if strings.TrimSpace(args["old_text"]) == "" {
		return "", errEdit
	}
	before, ok := writablePath(t.root, name, false)
	if !ok || before.Mode().Perm()&0222 == 0 {
		return "", errEdit
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Verify write access without truncating the original.
	f, err := t.root.OpenFile(name, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", errEdit
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		f.Close()
		return "", errEdit
	}
	data, err := io.ReadAll(f)
	if closeErr := f.Close(); err != nil || closeErr != nil || !utf8.Valid(data) {
		return "", errEdit
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	updated, err := fuzzyReplace(string(data), args["old_text"], args["new_text"])
	if err != nil {
		return "", err
	}
	if err := t.replace(ctx, name, before, updated); err != nil {
		return "", err
	}
	return name, nil
}

func (t *EditFileTool) replace(ctx context.Context, name string, before os.FileInfo, data string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp := path.Join(path.Dir(name), ".edit-"+rand.Text())
	f, err := t.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errEdit
	}
	committed := false
	defer func() {
		if !committed {
			t.root.Remove(tmp)
		}
	}()
	n, err := f.WriteString(data)
	if err == nil && n == len(data) {
		err = restoreEditMode(f, before)
	}
	if closeErr := f.Close(); err != nil || n != len(data) || closeErr != nil {
		return errEdit
	}
	now, ok := writablePath(t.root, name, false)
	if !ok || !os.SameFile(before, now) || before.Mode() != now.Mode() {
		return errEdit
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if t.root.Rename(tmp, name) != nil {
		return errEdit
	}
	committed = true
	return nil
}

func restoreEditMode(f *os.File, before os.FileInfo) error {
	// Never transfer set-ID bits to a different owner or group.
	if before.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		tmp, err := f.Stat()
		if err != nil {
			return errEdit
		}
		src, dst := before.Sys().(*syscall.Stat_t), tmp.Sys().(*syscall.Stat_t)
		if src.Uid != dst.Uid || src.Gid != dst.Gid {
			return errEdit
		}
	}
	// A filesystem can silently clear special bits even when Chmod succeeds.
	if err := f.Chmod(before.Mode()); err != nil {
		return errEdit
	}
	info, err := f.Stat()
	if err != nil || info.Mode() != before.Mode() {
		return errEdit
	}
	return nil
}

// Search again one byte after the first start to include overlapping matches.
func uniqueIndex(s, target string) (int, error) {
	i := strings.Index(s, target)
	if i >= 0 && strings.Contains(s[i+1:], target) {
		return -1, errAmbiguous
	}
	return i, nil
}

// Record only the normalized offsets of collapsed CRLF pairs. A boundary
// advances one extra original byte for each pair strictly before it.
func normalized(s string) (string, func(int) int) {
	var pairs []int
	for start := 0; ; {
		i := strings.Index(s[start:], "\r\n")
		if i < 0 {
			break
		}
		pairs = append(pairs, start+i-len(pairs))
		start += i + 2
	}
	return strings.ReplaceAll(s, "\r\n", "\n"), func(i int) int {
		count, _ := slices.BinarySearch(pairs, i)
		return i + count
	}
}

func fuzzyReplace(original, oldText, newText string) (string, error) {
	if strings.TrimSpace(oldText) == "" {
		return "", errEdit
	}
	i, err := uniqueIndex(original, oldText)
	if err != nil {
		return "", err
	}
	if i >= 0 {
		return original[:i] + newText + original[i+len(oldText):], nil
	}
	view, offset := normalized(original)
	old := strings.ReplaceAll(oldText, "\r\n", "\n")
	for _, target := range []string{old, strings.TrimSpace(old)} {
		i, err := uniqueIndex(view, target)
		if err != nil {
			return "", err
		}
		if i >= 0 {
			return original[:offset(i)] + newText + original[offset(i+len(target)):], nil
		}
	}
	start, end, err := lineWindow(view, old)
	if err != nil {
		return "", err
	}
	return original[:offset(start)] + newText + original[offset(end):], nil
}

func lineWindow(view, old string) (int, int, error) {
	target := strings.Split(strings.TrimSuffix(old, "\n"), "\n")
	for i := range target {
		target[i] = strings.TrimSpace(target[i])
	}
	lines := strings.Split(view, "\n")
	starts := make([]int, len(lines))
	for i := 1; i < len(lines); i++ {
		starts[i] = starts[i-1] + len(lines[i-1]) + 1
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	trailing := strings.HasSuffix(old, "\n")
	start, end := -1, 0
	for i := 0; i+len(target) <= len(lines); i++ {
		last := i + len(target) - 1
		if trailing && last == len(lines)-1 {
			break
		}
		if !slices.Equal(lines[i:last+1], target) {
			continue
		}
		if start >= 0 {
			return 0, 0, errAmbiguous
		}
		start, end = starts[i], len(view)
		if last+1 < len(lines) {
			end = starts[last+1]
			if !trailing {
				end--
			}
		}
	}
	if start < 0 {
		return 0, 0, errNoMatch
	}
	return start, end, nil
}
