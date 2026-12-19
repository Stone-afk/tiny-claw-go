package eval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestConfig(t *testing.T) {
	for _, s := range []string{`{"name":"app","version":"v2.0.0"}`, `{"version":"v2.0.0","name":"other"}`, `{"name":"app","version":"v2.0.0","version":"v2.0.0"}`, `{"name":"app","version":"v2.0.0"}{}`, `{"version":"v2.0.0"}`, `{"other":"v2.0.0"}`, "{"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if err := validateConfig(t.Context(), dir); (err == nil) != (s == `{"name":"app","version":"v2.0.0"}`) {
			t.Errorf("%s: %v", s, err)
		}
	}
}
func TestMultiplyGrading(t *testing.T) {
	for _, body := range []string{"missing", "", "t.Skip()", "if Multiply(1,1)!=1 {}", "undefined", "if Multiply(2,3)!=6 {t.Fatal(\"wrong\")}"} {
		dir := t.TempDir()
		tc := Cases()[1]
		if err := tc.Setup(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
		if body != "missing" {
			if err := os.WriteFile(filepath.Join(dir, "math_test.go"), []byte("package math\nimport \"testing\"\nfunc TestM(t *testing.T){"+body+"}"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := tc.Validate(t.Context(), dir); (err == nil) != (body == "if Multiply(2,3)!=6 {t.Fatal(\"wrong\")}") {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestRejectNonAssertions(t *testing.T) {
	for _, extra := range []string{
		"func init(){}",
		"//go:noinline\nfunc TestM(t *testing.T){}",
		"func TestMain(m *testing.M){}",
		"func TestM(t *testing.T){ Multiply := TestM; Multiply(t) }",
		"func TestM(t *testing.T){ panic(1) }",
		"func TestM(t *testing.T){for{}}",
		"func TestM(t *testing.T){testing.Main(nil,nil,nil,nil)}",
		"import \"os\"\nfunc TestM(t *testing.T){os.Exit(1)}",
	} {
		if assertionSource([]byte("package math\nimport \"testing\"\n" + extra)) {
			t.Errorf("accepted %s", extra)
		}
	}
}

func TestMutationInfrastructureFailure(t *testing.T) {
	dir := t.TempDir()
	if err := Cases()[1].Setup(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "math_test.go"), []byte("package math\ninvalid syntax"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := grade(t.Context(), dir, true); err == nil {
		t.Fatal("compile failure counted as assertion")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := grade(ctx, dir, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
