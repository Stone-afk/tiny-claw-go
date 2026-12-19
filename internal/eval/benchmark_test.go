package eval

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stone/tiny-claw-go/internal/provider"
)

func TestBenchmarkSuite(t *testing.T) {
	for _, empty := range []bool{false, true} {
		var report bytes.Buffer
		r := BenchmarkRunner{Root: t.TempDir(), Model: "deepseek-flash", Output: &report, Mode: "offline", Factory: func(tc TestCase) (provider.LLMProvider, error) {
			if empty && tc.ID == "config" {
				return &demo{}, nil
			}
			return Offline(tc)
		}}
		got := r.RunSuite(t.Context(), Cases())
		t.Log(report.String())
		calls := 4
		if empty {
			calls = 3
			if got[0].Stage != "validate" || got[0].Error != "config.json version: want v2.0.0, got v1.0.0" {
				t.Fatal(got)
			}
			trace, err := os.ReadFile(got[0].Trace)
			if err != nil || bytes.Contains(trace, []byte("Tool.Execute")) || !bytes.Contains(trace, []byte("Turn-1")) {
				t.Fatal(err, string(trace))
			}
			t.Log(string(trace))
		}
		if got[0].Passed == empty || !got[1].Passed || !strings.Contains(report.String(), fmt.Sprintf("CNY=%.9f", float64(calls)*.000018)) {
			t.Fatal(got)
		}
	}
}
