package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func newVault(t *testing.T, patterns ...string) (*Vault, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "wiki")
	must(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "a.md"), []byte("# A"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "sub", "b.md"), []byte("# B"), 0o644))
	must(t, os.WriteFile(filepath.Join(base, "secret.md"), []byte("secret"), 0o644))
	v, err := Open(dir, NewIgnore(patterns))
	must(t, err)
	t.Cleanup(func() { v.Close() })
	return v, dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCleanRejectsEscapes(t *testing.T) {
	v, _ := newVault(t)
	bad := []string{
		"", "/", ".", "..", "/../secret.md", "../secret.md", "sub/../../secret.md",
		"/sub/../../secret.md", "..\\secret.md", "/.git/config", "sub/.env", ".hidden.md",
		"a.md\x00", "node_modules/x.md",
	}
	for _, p := range bad {
		if rel, err := v.Clean(p); err == nil {
			t.Errorf("Clean(%q) = %q, want error", p, rel)
		}
	}
	good := map[string]string{
		"/a.md": "a.md", "a.md": "a.md", "/sub/b.md": "sub/b.md", "./sub//b.md": "sub/b.md",
		"sub\\b.md": "sub/b.md", "/sub/./b.md": "sub/b.md",
	}
	for in, want := range good {
		if got, err := v.Clean(in); err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestCleanNoteRequiresMarkdown(t *testing.T) {
	v, _ := newVault(t)
	if _, err := v.CleanNote("/sub/b.md"); err != nil {
		t.Error(err)
	}
	for _, p := range []string{"/sub", "/a.txt", "/x.mdx"} {
		if _, err := v.CleanNote(p); !errors.Is(err, ErrNotNote) {
			t.Errorf("CleanNote(%q) err = %v, want ErrNotNote", p, err)
		}
	}
}

func TestOperationsStayInside(t *testing.T) {
	v, dir := newVault(t)
	// Even if a caller skips Clean, os.Root refuses to leave the folder.
	if _, err := v.ReadFile("../secret.md"); err == nil {
		t.Error("ReadFile escaped the wiki")
	}
	if err := v.CreateFile("../planted.md", []byte("x")); err == nil {
		t.Error("CreateFile escaped the wiki")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "planted.md")); err == nil {
		t.Error("planted.md was created outside the wiki")
	}
	if err := v.RemoveAll(".."); err == nil {
		t.Error("RemoveAll(..) succeeded")
	}
	if err := v.RemoveAll(""); err == nil {
		t.Error("RemoveAll(\"\") succeeded")
	}
	// A symlink pointing outside can't be followed either.
	must(t, os.Symlink(filepath.Join(filepath.Dir(dir), "secret.md"), filepath.Join(dir, "link.md")))
	if _, err := v.ReadFile("link.md"); err == nil {
		t.Error("ReadFile followed a symlink out of the wiki")
	}
}

func TestWriteFileIsAtomicAndKeepsMode(t *testing.T) {
	v, dir := newVault(t)
	must(t, os.Chmod(filepath.Join(dir, "a.md"), 0o600))
	must(t, v.WriteFile("a.md", []byte("# New")))
	data, err := os.ReadFile(filepath.Join(dir, "a.md"))
	must(t, err)
	if string(data) != "# New" {
		t.Errorf("content = %q", data)
	}
	info, _ := os.Stat(filepath.Join(dir, "a.md"))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestCreateFileAndMoveNeverOverwrite(t *testing.T) {
	v, _ := newVault(t)
	if err := v.CreateFile("a.md", []byte("x")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("CreateFile over existing: %v", err)
	}
	if err := v.Move("a.md", "sub/b.md"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Move over existing: %v", err)
	}
	if err := v.Move("sub", "sub/inner"); err == nil {
		t.Error("moved a folder into itself")
	}
	must(t, v.Move("a.md", "new/dir/a.md"))
	if _, err := v.Stat("new/dir/a.md"); err != nil {
		t.Error(err)
	}
}

func TestWalkSkipsIgnored(t *testing.T) {
	v, dir := newVault(t, "drafts/", "*.tmp.md", "!keep.tmp.md")
	for _, f := range []string{"drafts/x.md", "c.tmp.md", "keep.tmp.md", ".git/HEAD", "node_modules/m/readme.md"} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755))
		must(t, os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644))
	}
	var seen []string
	must(t, v.Walk(func(rel string, d fs.DirEntry) error {
		if !d.IsDir() {
			seen = append(seen, rel)
		}
		return nil
	}))
	sort.Strings(seen)
	want := []string{"a.md", "keep.tmp.md", "sub/b.md"}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Errorf("walk = %v, want %v", seen, want)
	}
	if _, err := v.Clean("drafts/x.md"); err == nil {
		t.Error("Clean allowed a path inside an ignored folder")
	}
}

func TestIgnorePatterns(t *testing.T) {
	ig := NewIgnore([]string{"/build", "docs/**/old", "*.log", "tmp/", "# comment"})
	cases := []struct {
		path  string
		dir   bool
		match bool
	}{
		{"build", true, true},
		{"sub/build", true, false},
		{"docs/a/b/old", true, true},
		{"docs/old", true, true},
		{"x/y.log", false, true},
		{"tmp", false, false},
		{"tmp/a.md", false, true},
		{"notes/a.md", false, false},
	}
	for _, c := range cases {
		if got := ig.Match(c.path, c.dir); got != c.match {
			t.Errorf("Match(%q, dir=%v) = %v, want %v", c.path, c.dir, got, c.match)
		}
	}
}
