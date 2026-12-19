package observability

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

type Span struct {
	Name       string         `json:"name"`
	StartTime  time.Time      `json:"start_time"`
	EndTime    time.Time      `json:"end_time"`
	DurationMs int64          `json:"duration_ms"`
	Attributes map[string]any `json:"attributes"`
	Children   []*Span        `json:"children"`
	mu         sync.Mutex
}

type spanKey struct{}

func CurrentSpan(ctx context.Context) *Span {
	s, _ := ctx.Value(spanKey{}).(*Span)
	return s
}

// IDTag correlates trace records without storing raw session or provider IDs.
func IDTag(id string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
}

func StartRun(ctx context.Context, sessionID string) (context.Context, *Span) {
	ctx, s := startSpan(ctx, nil, "Agent.Run")
	s.AddAttribute("session_tag", IDTag(sessionID))
	return ctx, s
}

func StartSpan(ctx context.Context, name string) (context.Context, *Span) {
	return startSpan(ctx, CurrentSpan(ctx), name)
}

func startSpan(ctx context.Context, parent *Span, name string) (context.Context, *Span) {
	s := &Span{Name: name, StartTime: time.Now(), Attributes: make(map[string]any), Children: []*Span{}}
	if parent != nil {
		parent.mu.Lock()
		if parent.EndTime.IsZero() {
			parent.Children = append(parent.Children, s)
		}
		parent.mu.Unlock()
	}
	return context.WithValue(ctx, spanKey{}, s), s
}

func (s *Span) AddAttribute(key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.EndTime.IsZero() {
		s.Attributes[key] = value
	}
}

func Status(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "cancelled"
	default:
		return "error"
	}
}

func (s *Span) EndSpan(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.EndTime.IsZero() {
		s.EndTime = time.Now()
		s.DurationMs = max(0, s.EndTime.Sub(s.StartTime).Milliseconds())
		s.Attributes["status"] = status
	}
}

// ExportTraceToFile requires a completed run with all workers joined.
// Errors identify the failed stage without exposing paths or payloads.
func ExportTraceToFile(workDir string, run *Span) error {
	if workDir == "" {
		return errors.New("missing workspace")
	}
	tag, ok := run.Attributes["session_tag"].(string)
	if _, err := hex.DecodeString(tag); !ok || err != nil || len(tag) != sha256.Size*2 || run.EndTime.IsZero() {
		return errors.New("invalid run")
	}
	data, err := json.Marshal(run)
	if err != nil {
		return errors.New("encode")
	}
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return errors.New("open workspace")
	}
	defer root.Close()
	traces, err := openTraces(root)
	if err != nil {
		return err
	}
	defer traces.Close()
	for stamp := run.StartTime.UnixNano(); ; stamp++ {
		name := fmt.Sprintf("trace_%s_%d.json", tag, stamp)
		f, err := traces.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return errors.New("create file")
		}
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			if err := traces.Remove(name); err != nil {
				return errors.New("cleanup after write or close")
			}
			if writeErr != nil {
				return errors.New("write file")
			}
			return errors.New("close file")
		}
		return nil
	}
}

func openTraces(root *os.Root) (*os.Root, error) {
	const dir = ".claw/traces"
	if err := root.MkdirAll(dir, 0700); err != nil {
		return nil, errors.New("create directory")
	}
	traces, err := root.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("open directory")
	}
	return traces, nil
}

// CheckWorkspace verifies both task writes and trace creation before a
// billable request. A later export can still fail, e.g. if the disk fills.
func CheckWorkspace(workDir string) error {
	root, err := os.OpenRoot(workDir)
	if err != nil {
		return errors.New("cannot open workspace")
	}
	defer root.Close()
	if !writable(root) {
		return errors.New("workspace is not writable")
	}
	traces, err := openTraces(root)
	if err != nil {
		return fmt.Errorf("cannot prepare workspace traces: %w", err)
	}
	defer traces.Close()
	if !writable(traces) {
		return errors.New("workspace trace directory is not writable")
	}
	return nil
}

func writable(dir *os.Root) bool {
	// Respect an explicitly read-only directory even under elevated privileges.
	if info, err := dir.Stat("."); err != nil || info.Mode().Perm()&0222 == 0 {
		return false
	}
	name := ".claw-check-" + rand.Text()
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	_, writeErr := f.Write([]byte{0})
	closeErr := f.Close()
	return dir.Remove(name) == nil && writeErr == nil && closeErr == nil
}
