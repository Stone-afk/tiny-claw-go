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
		return errors.New("cannot create Feishu demo workspace")
	}
	defer func() {
		if os.RemoveAll(root) != nil {
			err = errors.Join(err, errors.New("cannot remove Feishu demo workspace"))
		}
	}()
	if err = os.WriteFile(filepath.Join(root, "README.md"), []byte("demo-release=blue"), 0600); err != nil {
		return errors.New("cannot write Feishu demo sample")
	}
	reader, err := tools.NewReadFileTool(root)
	if err != nil {
		return errors.New("cannot open Feishu demo workspace")
	}
	defer func() {
		if reader.Close() != nil {
			err = errors.Join(err, errors.New("cannot close Feishu demo workspace"))
		}
	}()
	registry := tools.NewRegistry()
	registry.Register(reader)
	return run(root, registry)
}
