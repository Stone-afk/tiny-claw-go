package main

import (
	"os"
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

func TestFeishuDemoInvalidTempDir(t *testing.T) {
	const marker = "PRIVATE-FEISHU-TMPDIR"
	for _, kind := range []string{"missing", "file"} {
		t.Run(kind, func(t *testing.T) {
			tmp := filepath.Join(t.TempDir(), marker)
			if kind == "file" {
				if err := os.WriteFile(tmp, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("TMPDIR", tmp)
			var out strings.Builder
			if err := runFeishuDemo(t.Context(), &out); err == nil || err.Error() != "cannot create Feishu demo workspace" || out.Len() != 0 {
				t.Fatal(err)
			}
		})
	}
}
