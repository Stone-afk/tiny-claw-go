package feishu

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/stone/tiny-claw-go/internal/tools"
)

// WithSample owns a private read-only demo registry until run returns.
// The caller must join all bot tasks before returning.
func WithSample(run func(string, tools.Registry) error) (err error) {
	root, err := os.MkdirTemp("", "claw-feishu-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	if err = os.WriteFile(filepath.Join(root, "README.md"), []byte("demo-release=blue"), 0600); err != nil {
		return err
	}
	reader, err := tools.NewReadFileTool(root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	registry := tools.NewRegistry()
	registry.Register(reader)
	return run(root, registry)
}
