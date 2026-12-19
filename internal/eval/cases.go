package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/schema"
)

const (
	config = `{"version":"v1.0.0","name":"app"}`
	module = "module bench\n\ngo 1.25\n"
	source = "package math\nfunc Multiply(a,b int) int { return a*b }\n"
)

func fixture(files map[string]string) func(context.Context, string) error {
	return func(ctx context.Context, dir string) error {
		for name, data := range files {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
				return err
			}
		}
		return nil
	}
}
func Cases() []TestCase {
	return []TestCase{
		{ID: "config", Name: "Edit version", Writable: "config.json", TaskPrompt: "Use edit_file to change only version in config.json from v1.0.0 to v2.0.0.", Setup: fixture(map[string]string{"config.json": config}), Validate: validateConfig, MaxTurns: 6, Timeout: 2 * time.Minute},
		{ID: "multiply", Name: "Test Multiply", Writable: "math_test.go", TaskPrompt: "Read math.go and write math_test.go in package math. Import only testing. Use only simple TestMultiply(t *testing.T) with direct if assertions on Multiply and t.Error or t.Fatal. No helper functions, loops or directives.", Setup: fixture(map[string]string{"go.mod": module, "math.go": source}), Validate: validateMultiply, MaxTurns: 6, Timeout: 2 * time.Minute},
	}
}
func validateConfig(_ context.Context, dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	invalid := errors.New("config.json: expected exactly name and version strings")
	if err != nil || !json.Valid(raw) {
		return invalid
	}
	// Token decoding keeps duplicate keys visible, including escaped aliases.
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return invalid
	}
	values := map[string]string{}
	for d.More() {
		k, _ := d.Token()
		val, _ := d.Token()
		key, ok := k.(string)
		value, isString := val.(string)
		if _, seen := values[key]; seen || !ok || !isString {
			return invalid
		}
		values[key] = value
	}
	if len(values) != 2 || values["name"] != "app" {
		return invalid
	}
	switch values["version"] {
	case "v2.0.0":
		return nil
	case "v1.0.0":
		return errors.New("config.json version: want v2.0.0, got v1.0.0")
	default:
		return errors.New("config.json version: want v2.0.0")
	}
}

// Offline supplies deterministic model replies for the built-in exercises.
func Offline(tc TestCase) (provider.LLMProvider, error) {
	builtins := Cases()
	switch {
	case tc.ID == builtins[0].ID && tc.TaskPrompt == builtins[0].TaskPrompt:
		return &demo{call: schema.ToolCall{ID: "edit", Name: "edit_file", Arguments: json.RawMessage(`{"path":"config.json","old_text":"v1.0.0","new_text":"v2.0.0"}`)}}, nil
	case tc.ID == builtins[1].ID && tc.TaskPrompt == builtins[1].TaskPrompt:
		args, _ := json.Marshal(map[string]string{"path": "math_test.go", "content": `package math
import "testing"
func TestMultiply(t *testing.T) {
 if Multiply(2,3)!=6 { t.Fatal("wrong product") }
}
`})
		return &demo{call: schema.ToolCall{ID: "write", Name: "write_file", Arguments: args}}, nil
	}
	return nil, errors.New("offline requires built-in cases")
}

type demo struct{ call schema.ToolCall }

func (d *demo) Generate(context.Context, []schema.Message, []schema.ToolDefinition) (*schema.Message, error) {
	m := &schema.Message{Role: schema.RoleAssistant, Usage: &schema.Usage{PromptTokens: 100, CompletionTokens: 20}}
	if d.call.Name != "" {
		m.ToolCalls = []schema.ToolCall{d.call}
		d.call = schema.ToolCall{}
	} else {
		m.Content = "Done"
	}
	return m, nil
}
