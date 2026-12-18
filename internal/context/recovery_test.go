package session

import (
	"strings"
	"testing"
)

func TestRecovery(t *testing.T) {
	for _, tc := range []struct{ name, tool, raw, action string }{
		{"stale", "edit_file", "请重新读取文件", "read_file"},
		{"english stale", "edit_file", "edit target not found", "read_file"},
		{"multiple", "edit_file", "请补充上下文", "唯一"},
		{"english multiple", "edit_file", "ambiguous edit", "唯一"},
		{"path", "read_file", " no such file or directory\n", "相对路径"},
		{"write", "write_file", "permission denied", "停止"},
		{"permission priority", "bash", "permission denied: syntax error", "停止"},
		{"command", "bash", "bash: exit\ncommand not found", "可用命令"},
		{"timeout priority", "bash", "bash: timeout\npermission denied", "缩小"},
		{"deadline", "bash", "context deadline exceeded", "缩小"},
		{"syntax", "bash", "syntax error", "引号"},
		{"unknown", "other", "permission denied", ""},
		{"wrong tool", "read_file", "请重新读取文件", ""},
		{"wrong path", "bash", "no such file or directory", ""},
		{"empty", "bash", "", ""},
		{"generic", "edit_file", "tool execution failed", ""},
		{"status", "bash", "bash: exit", ""},
		{"cancel", "bash", "bash: canceled", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := (RecoveryManager{}).AnalyzeAndInject(tc.tool, tc.raw)
			const marker = "\n\n[系统救援指南]: "
			if tc.action == "" {
				if got != tc.raw {
					t.Fatal(got)
				}
				return
			}
			hint, ok := strings.CutPrefix(got, tc.raw+marker)
			if !ok || strings.Contains(hint, marker) || !strings.Contains(hint, tc.action) {
				t.Fatal(got)
			}
		})
	}
}
