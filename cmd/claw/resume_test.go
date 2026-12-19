package main

import (
	"strings"
	"testing"
)

func TestCLIResume(t *testing.T) {
	f := newFixture(t)
	const manual = "人工保留\r\n验证原始测试\n"
	const done = "- [x] synchronize\n"
	put(t, f.dir, "PLAN.md", manual)
	put(t, f.dir, "TODO.md", done+pending)
	put(t, f.dir, "count.go", fixedSource())
	steps := []step{fileRead("PLAN.md", manual), fileRead("TODO.md", done+pending)}
	// Leave a previous run's failed trace and usage in the same directory.
	exercise(t, f, steps, "")
	exercise(t, f, append(steps, command(raceCommand, "exit=0"), edit("TODO.md", pending, complete)), "验证通过")
	if read(t, f.dir, "PLAN.md") != manual || read(t, f.dir, "TODO.md") != done+complete || len(f.runs) != 1 {
		t.Fatal("lost progress")
	}
}

func TestCLIFailedVerification(t *testing.T) {
	f := newFixture(t)
	put(t, f.dir, "PLAN.md", plan)
	put(t, f.dir, "TODO.md", pending)
	put(t, f.dir, "count.go", strings.Replace(fixedSource(), "return n", "return n-1", 1))
	exercise(t, f, []step{fileRead("PLAN.md", plan), fileRead("TODO.md", pending), command(raceCommand, "exit=0"), edit("TODO.md", pending, complete)}, "")
	if len(f.runs) != 1 || f.runs[0].code <= 0 || !strings.Contains(f.runs[0].output, "got 999, want 1000") || strings.Contains(f.runs[0].output, "DATA RACE") || read(t, f.dir, "TODO.md") != pending {
		t.Fatal("failed verification marked complete")
	}
}
