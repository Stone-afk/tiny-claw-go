package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeishuDemo(t *testing.T) {
	var out strings.Builder
	if err := runFeishuDemo(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "chat_test_A 开始 read_file\nchat_test_A read_file 成功\nchat_test_A demo-release=blue\n" {
		t.Fatal(out.String())
	}
}

func TestFeishuDemoIsolation(t *testing.T) {
	out := checkDemoIsolation(t, buildTestCLI(t), "feishu")
	if out != "tiny-claw-go 启动\nchat_test_A 开始 read_file\nchat_test_A read_file 成功\nchat_test_A demo-release=blue\n" {
		t.Fatal(out)
	}
}

func TestFeishuDemoInvalidTempDir(t *testing.T) {
	binary := buildTestCLI(t)
	const marker = "PRIVATE-FEISHU-TMPDIR"
	for _, kind := range []string{"missing", "file"} {
		t.Run(kind, func(t *testing.T) {
			tmp := filepath.Join(t.TempDir(), marker)
			if kind == "file" {
				if err := os.WriteFile(tmp, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			out, logs, err := runTestCLI(t, binary, "", []string{"LLM_PROTOCOL=", "CLAW_LOCAL_DEMO=feishu", "TMPDIR=" + tmp})
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
				t.Fatalf("expected exit 1, got %v", err)
			}
			if strings.Contains(out, marker) || strings.Contains(logs, marker) {
				t.Fatal("temporary path disclosed")
			}
			if strings.TrimSpace(logs) != "cannot create Feishu demo workspace" {
				t.Fatal("unexpected initialization diagnostic")
			}
		})
	}
}
