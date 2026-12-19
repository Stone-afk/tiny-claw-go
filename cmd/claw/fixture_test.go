package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stone/tiny-claw-go/internal/schema"
	"github.com/stone/tiny-claw-go/internal/tools"
)

const raceCommand = "go test -race -count=1 ./..."
const module = "module counter\n\ngo 1.25\n"
const broken = `package counter

import "sync"

func Count() int {
 var wg sync.WaitGroup
 n := 0
 wg.Add(1000)
 for range 1000 {
  go func() {
   defer wg.Done()
   n++
  }()
 }
 wg.Wait()
 return n
}
`
const assertion = `package counter

import "testing"

func TestCount(t *testing.T) {
 if n := Count(); n != 1000 { t.Fatalf("got %d, want 1000", n) }
}
`

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type evidence struct {
	code   int
	output string
}
type fixture struct {
	dir  string
	runs []evidence
}

func newFixture(t *testing.T) *fixture {
	dir := t.TempDir()
	put(t, dir, "go.mod", module)
	put(t, dir, "count.go", broken)
	put(t, dir, "count_test.go", assertion)
	return &fixture{dir: dir}
}

func (f *fixture) Name() string { return "bash" }
func (f *fixture) Definition() schema.ToolDefinition {
	return schema.ToolDefinition{Name: "bash", Description: "list or test fixture", InputSchema: stringSchema("command")}
}
func (f *fixture) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, _ := decoder.Token()
	key, _ := decoder.Token()
	var command string
	if !json.Valid(raw) || start != json.Delim('{') || key != "command" || decoder.Decode(&command) != nil || decoder.More() {
		return "", errors.New("invalid command")
	}
	switch command {
	case "ls":
		entries, err := os.ReadDir(f.dir)
		if err != nil {
			return "", err
		}
		var names []string
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				names = append(names, entry.Name())
			}
		}
		return strings.Join(names, "\n"), nil
	case raceCommand:
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "test", "-race", "-count=1", "./...")
		cmd.Dir = f.dir
		cmd.Env = append(cliTestEnv(), "GOWORK=off", "GOENV=off", "GOTOOLCHAIN=local", "CGO_ENABLED=1")
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if cmd.ProcessState == nil {
			return "", err
		}
		result := evidence{cmd.ProcessState.ExitCode(), string(out)}
		f.runs = append(f.runs, result)
		if err != nil {
			return "", &tools.BashError{Kind: "exit"}
		}
		return fmt.Sprintf("exit=%d %s", result.code, out), nil
	default:
		return "", errors.New("command denied")
	}
}

func TestFixtureCommandBoundary(t *testing.T) {
	f := newFixture(t)
	for _, cmd := range []string{"ls ..", "ls; pwd", "pwd", raceCommand + " -v", raceCommand + "\n", "go test ../..."} {
		raw, _ := json.Marshal(map[string]string{"command": cmd})
		if _, err := f.Execute(t.Context(), raw); err == nil {
			t.Fatal(cmd)
		}
	}
	for _, raw := range []string{`{"command":"pwd","command":"ls"}`, `{"command":"ls","dir":".."}`, `{"command":"ls"}{}`} {
		if _, err := f.Execute(t.Context(), json.RawMessage(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	if len(f.runs) != 0 {
		t.Fatal("unexpected execution")
	}
}
