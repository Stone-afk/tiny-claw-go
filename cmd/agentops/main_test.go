package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfiguration(t *testing.T) {
	dir := fixture(t)
	raw, _ := json.Marshal(map[string]string{"a": dir})
	settings := map[string]string{"FEISHU_APP_ID": "test", "FEISHU_APP_SECRET": "private", "FEISHU_VERIFY_TOKEN": "token", "FEISHU_APPROVER_OPEN_ID": "owner", "AGENTOPS_WORKSPACES": string(raw), "LLM_API_KEY": "private"}
	for k, v := range settings {
		t.Setenv(k, v)
	}
	for _, k := range []string{"LLM_PROTOCOL", "LLM_MODEL", "LLM_BASE_URL", "FEISHU_ENCRYPT_KEY"} {
		t.Setenv(k, "")
	}
	for k, v := range settings {
		t.Setenv(k, " ")
		if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), k) || strings.Contains(err.Error(), "private") {
			t.Errorf("%s %v", k, err)
		}
		t.Setenv(k, v)
	}
	if _, err := loadConfig(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LLM_MODEL", "claude-test")
	t.Setenv("LLM_BASE_URL", "https://example.invalid")
	t.Setenv("LLM_PROTOCOL", "openai")
	if _, err := loadConfig(); err == nil {
		t.Fatal("protocol mismatch")
	}
	t.Setenv("LLM_PROTOCOL", "anthropic")
	if _, err := loadConfig(); err != nil {
		t.Fatal(err)
	}
	for _, dirs := range []map[string]string{{"a": dir, "b": dir}, {"a": dir, "b": filepath.Join(dir, ".claw")}, {"a": filepath.Join(dir, "missing")}, {"a": filepath.Join(dir, "nginx.conf")}, {}} {
		raw, _ := json.Marshal(dirs)
		t.Setenv("AGENTOPS_WORKSPACES", string(raw))
		if _, err := loadConfig(); err == nil {
			t.Error(dirs)
		}
	}
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, ".claw"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(map[string]string{"a": bad})
	t.Setenv("AGENTOPS_WORKSPACES", string(raw))
	if _, err := loadConfig(); err == nil {
		t.Fatal("no trace storage")
	}
}
