package main

import (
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
