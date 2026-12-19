package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Accept a narrow exercise language before compiling any submitted code.
// Temporary directories alone are not a sandbox.
func assertionSource(src []byte) bool {
	if len(src) > 32768 {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), "math_test.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || f.Name.Name != "math" || len(f.Imports) != 1 || f.Imports[0].Name != nil || f.Imports[0].Path.Value != `"testing"` {
		return false
	}
	for _, group := range f.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//go:") || strings.HasPrefix(c.Text, "//line ") || strings.HasPrefix(c.Text, "/*line ") {
				return false
			}
		}
	}
	for _, decl := range f.Decls {
		if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			continue
		}
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Name.Name == "TestMain" || fn.Body == nil || fn.Type.Results != nil || fn.Type.TypeParams != nil || len(fn.Type.Params.List) != 1 {
			return false
		}
		param := fn.Type.Params.List[0]
		if len(param.Names) != 1 || types.ExprString(param.Type) != "*testing.T" {
			return false
		}
		receiver := param.Names[0].Name
		valid := true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if n == nil || !valid {
				return false
			}
			switch x := n.(type) {
			case *ast.BlockStmt, *ast.IfStmt, *ast.ExprStmt, *ast.BasicLit, *ast.Ident, *ast.ParenExpr:
			case *ast.AssignStmt:
				valid = x.Tok == token.DEFINE
				// Keep Multiply bound to the fixture, never a submitted function alias.
				for _, lhs := range x.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok || id.Name == "Multiply" || id.Name == receiver {
						valid = false
					}
				}
			case *ast.UnaryExpr:
				valid = x.Op == token.SUB || x.Op == token.ADD || x.Op == token.NOT
			case *ast.BinaryExpr:
				switch x.Op {
				case token.EQL, token.NEQ, token.LAND, token.LOR, token.ADD, token.SUB, token.MUL, token.LSS, token.GTR, token.LEQ, token.GEQ:
				default:
					valid = false
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok {
					valid = id.Name == "Multiply"
				} else {
					_, valid = x.Fun.(*ast.SelectorExpr)
				}
			case *ast.SelectorExpr:
				id, ok := x.X.(*ast.Ident)
				valid = ok && id.Name == receiver
				switch x.Sel.Name {
				case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow":
				default:
					valid = false
				}
			default:
				valid = false
			}
			return valid
		})
		if !valid {
			return false
		}
	}
	return true
}

func validateMultiply(ctx context.Context, dir string) error {
	for name, want := range map[string]string{"go.mod": module, "math.go": source} {
		if raw, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(raw) != want {
			return errors.New("trusted fixture changed")
		}
	}
	submitted, err := os.ReadFile(filepath.Join(dir, "math_test.go"))
	if err != nil || !assertionSource(submitted) {
		return errors.New("expected math_test.go with simple testing assertions")
	}
	passed, err := grade(ctx, dir, false)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	copyDir, err := os.MkdirTemp("", "mutant-")
	if err != nil {
		return errors.New("cannot create mutation workspace")
	}
	defer os.RemoveAll(copyDir)
	files := map[string]string{"go.mod": module, "math.go": strings.Replace(source, "a*b", "a+b", 1), "math_test.go": string(submitted)}
	if fixture(files)(ctx, copyDir) != nil {
		return errors.New("cannot prepare mutation")
	}
	failed, err := grade(ctx, copyDir, true)
	if err != nil {
		return err
	}
	for name := range passed {
		if failed[name] {
			return nil
		}
	}
	return &commandFailure{1, "mutation: no matching failed assertion"}
}

type commandFailure struct {
	code    int
	summary string
}

func (e *commandFailure) Error() string { return e.summary }

type boundedOutput struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if left := (1 << 20) - b.buf.Len(); n > left {
		b.overflow = true
		p = p[:left]
	}
	b.buf.Write(p)
	return n, nil
}

func runCommand(ctx context.Context, dir, program string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"),
		"TMPDIR=" + os.TempDir(), "GOROOT=" + runtime.GOROOT(),
		"GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local",
		"GOPROXY=off", "GOSUMDB=off", "CGO_ENABLED=0",
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out boundedOutput
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, -1, ctx.Err()
	}
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() < 0 {
		return nil, -1, errors.New("grader unavailable")
	}
	code := cmd.ProcessState.ExitCode()
	if out.overflow || err != nil && code == 0 {
		return nil, code, &commandFailure{code, "grader output incomplete"}
	}
	return out.buf.Bytes(), code, nil
}

// A compiler failure or a bare exit 1 is not evidence of a failed assertion.
func grade(ctx context.Context, dir string, mutant bool) (map[string]bool, error) {
	data, code, err := runCommand(ctx, dir, filepath.Join(runtime.GOROOT(), "bin", "go"), "test", "-json", "-count=1", "math.go", "math_test.go")
	if err != nil {
		return nil, err
	}
	expected, action := 0, "pass"
	if mutant {
		expected, action = 1, "fail"
	}
	if code != expected {
		reason := "original: build or test failed"
		if mutant {
			reason = "mutation: expected a failing test"
		}
		return nil, &commandFailure{code, reason}
	}
	names := map[string]bool{}
	dec := json.NewDecoder(bytes.NewReader(data))
	packageAction := ""
	for {
		var event struct{ Action, Test string }
		err := dec.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, &commandFailure{code, "invalid test events"}
		}
		if event.Test == "" {
			packageAction = event.Action
		} else if event.Action == action {
			names[event.Test] = true
		}
	}
	if len(names) == 0 || packageAction != action {
		return nil, &commandFailure{code, "missing named test result"}
	}
	return names, nil
}
