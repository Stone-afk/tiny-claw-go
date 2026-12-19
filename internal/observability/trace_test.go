package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestTraceConcurrentChildren(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx, root := StartSpan(ctx, "root")
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			childCtx, child := StartSpan(ctx, "child")
			root.AddAttribute(fmt.Sprint(i), i)
			if childCtx.Done() != ctx.Done() {
				t.Error("lost cancellation")
			}
			child.EndSpan("ok")
		})
	}
	wg.Wait()
	root.EndSpan("ok")
	end := root.EndTime
	root.EndSpan("error")
	if end.IsZero() || root.EndTime != end || len(root.Children) != 64 || len(root.Attributes) != 65 || root.Attributes["status"] != "ok" {
		t.Fatal("incomplete or changed root")
	}
}

func TestTraceExclusiveExport(t *testing.T) {
	dir := t.TempDir()
	_, run := StartRun(t.Context(), "../../PRIVATE")
	run.EndSpan("ok")
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if err := ExportTraceToFile(dir, run); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	files, err := os.ReadDir(filepath.Join(dir, ".claw/traces"))
	if err != nil || len(files) != 12 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, ".claw/traces", f.Name()))
		if err != nil || !json.Valid(data) || strings.Contains(string(data), "PRIVATE") || !strings.HasPrefix(f.Name(), "trace_"+run.Attributes["session_tag"].(string)+"_") {
			t.Fatal(f.Name(), err)
		}
	}
}

func TestTraceInvalidDirectory(t *testing.T) {
	_, run := StartRun(t.Context(), "")
	run.EndSpan("ok")
	outside := t.TempDir()
	for _, link := range []bool{true, false} {
		dir := t.TempDir()
		path := filepath.Join(dir, ".claw")
		var err error
		if link {
			err = os.Symlink(outside, path)
		} else {
			err = os.WriteFile(path, nil, 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := ExportTraceToFile(dir, run); err == nil || strings.Contains(err.Error(), dir) {
			t.Fatal("expected redacted failure", err)
		}
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) > 0 {
		t.Fatal(entries, err)
	}
}
