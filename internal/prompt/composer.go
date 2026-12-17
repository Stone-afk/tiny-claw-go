package prompt

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stone/tiny-claw-go/internal/schema"
	"go.yaml.in/yaml/v3"
)

const base = "You are a helpful assistant. Use available tools when needed."

// Build takes a fresh snapshot of the optional workspace instructions.
func Build(workDir string) schema.Message {
	msg := schema.Message{Role: schema.RoleSystem, Content: base}
	if workDir == "" {
		return msg
	}
	dir := filepath.Clean(workDir)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return msg
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return msg
	}
	defer root.Close()

	var rules strings.Builder
	rules.WriteString(base)
	entries, _ := fs.ReadDir(root.FS(), ".")
	if hasEntry(entries, "AGENTS.md", 0) {
		if data, err := root.ReadFile("AGENTS.md"); err == nil && len(data) > 0 {
			rules.WriteString("\n\nProject rules:\n")
			rules.Write(data)
		}
	}
	if hasEntry(entries, ".claw", fs.ModeDir) {
		appendSkills(&rules, root)
	}
	msg.Content = rules.String()
	return msg
}

// Compare directory entries directly, including on case-insensitive filesystems.
// A regular file has no type bits. Links never match either allowed type.
func hasEntry(entries []fs.DirEntry, name string, kind fs.FileMode) bool {
	return slices.ContainsFunc(entries, func(entry fs.DirEntry) bool {
		return entry.Name() == name && entry.Type() == kind
	})
}

func appendSkills(rules *strings.Builder, root *os.Root) {
	entries, _ := fs.ReadDir(root.FS(), ".claw")
	if !hasEntry(entries, "skills", fs.ModeDir) {
		return
	}
	var files []string
	fs.WalkDir(root.FS(), ".claw/skills", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Name() == "SKILL.md" && entry.Type().IsRegular() {
			files = append(files, name)
		}
		return nil
	})
	// Depth-first traversal can visit a/SKILL.md before a-b/SKILL.md.
	slices.Sort(files)
	for _, file := range files {
		appendSkill(rules, root, file)
	}
}

func appendSkill(rules *strings.Builder, root *os.Root, file string) {
	f, err := root.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	lines := bufio.NewReader(f)
	first, err := lines.ReadString('\n')
	if err != nil || (first != "---\n" && first != "---\r\n") {
		return
	}
	var header strings.Builder
	for {
		line, err := lines.ReadString('\n')
		if line == "---\n" || line == "---\r\n" || (line == "---" && err == io.EOF) {
			break
		}
		if err != nil {
			return
		}
		header.WriteString(line)
	}
	var fields map[string]any
	if yaml.Unmarshal([]byte(header.String()), &fields) != nil {
		return
	}
	name, _ := fields["name"].(string)
	description, _ := fields["description"].(string)
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" || description == "" {
		return
	}
	// The header reader may already have buffered part of the body.
	body, err := io.ReadAll(lines)
	if err != nil {
		return
	}
	fmt.Fprintf(rules, "\n\nSkill: %s\nDescription: %s", name, description)
	if len(body) > 0 {
		rules.WriteByte('\n')
		rules.Write(body)
	}
}
