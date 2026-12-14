package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil || c.Title != "" || !c.UseGitignore() {
		t.Fatalf("defaults: %+v %v", c, err)
	}

	os.WriteFile(filepath.Join(dir, FileName), []byte("title: Docs\nhome: /README.md\nreadOnly: true\ngitignore: false\nignore:\n  - drafts/\n"), 0o644)
	c, err = Load(dir)
	if err != nil || c.Title != "Docs" || c.Home != "README.md" || !c.ReadOnly || c.UseGitignore() {
		t.Fatalf("loaded: %+v %v", c, err)
	}
	if !c.IgnoreRules(dir).Match("drafts/x.md", false) {
		t.Error("config ignore pattern not applied")
	}

	os.WriteFile(filepath.Join(dir, FileName), []byte("titel: typo\n"), 0o644)
	if _, err := Load(dir); err == nil {
		t.Error("unknown keys should be reported")
	}
	os.WriteFile(filepath.Join(dir, FileName), []byte(""), 0o644)
	if _, err := Load(dir); err != nil {
		t.Errorf("empty file: %v", err)
	}
}

func TestGitignore(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("build/\n*.log\n"), 0o644)
	os.WriteFile(filepath.Join(dir, FileName), []byte("ignore:\n  - \"!keep.log\"\n"), 0o644)
	c, _ := Load(dir)
	ig := c.IgnoreRules(dir)
	if !ig.Match("build/a.md", false) || !ig.Match("x.log", false) || ig.Match("keep.log", false) {
		t.Error("gitignore rules not applied, or config override ignored")
	}
}
