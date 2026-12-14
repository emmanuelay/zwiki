package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmanuelay/zwiki/internal/config"
)

func open(t *testing.T, cfg config.Config, files map[string]string) (*Wiki, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w, err := Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w, dir
}

func TestPage(t *testing.T) {
	w, _ := open(t, config.Config{}, map[string]string{
		"a.md":     "---\ntags: [x]\n---\n# Alpha\n\nSee [[Beta]].\n\n## Part",
		"sub/b.md": "# Beta\n\nBack to [alpha](../a.md#part).",
	})
	p, err := w.Page("/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Alpha" || len(p.Headings) != 2 || !strings.Contains(p.HTML, `data-path="/sub/b.md"`) {
		t.Errorf("page = %+v", p)
	}
	if len(p.Backlinks) != 1 || p.Backlinks[0].Path != "/sub/b.md" {
		t.Errorf("backlinks = %+v", p.Backlinks)
	}
	for _, bad := range []string{"/../a.md", "/sub", "/missing.md", "/a.txt"} {
		if _, err := w.Page(bad); err == nil {
			t.Errorf("Page(%q) should fail", bad)
		}
	}
}

func TestSaveDetectsConflicts(t *testing.T) {
	w, dir := open(t, config.Config{}, map[string]string{"a.md": "---\ntags:\n  - x\n---\n# A\n"})
	p, _ := w.Page("/a.md")

	// Someone edits the file on disk after the editor loaded it
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("# A, edited elsewhere\n"), 0o644)
	if _, err := w.Save("/a.md", "# Mine", p.Meta, p.Version); !errors.Is(err, ErrConflict) {
		t.Fatalf("save over a changed file: err = %v, want ErrConflict", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.md"))
	if string(data) != "# A, edited elsewhere\n" {
		t.Errorf("file was overwritten: %q", data)
	}

	w.Sync()
	p, _ = w.Page("/a.md")
	saved, err := w.Save("/a.md", "# Mine", p.Meta, p.Version)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Title != "Mine" || saved.Version == p.Version {
		t.Errorf("saved = %+v", saved)
	}
}

func TestReadOnly(t *testing.T) {
	w, _ := open(t, config.Config{ReadOnly: true}, map[string]string{"a.md": "# A"})
	if _, err := w.Save("/a.md", "x", nil, ""); !errors.Is(err, ErrReadOnly) {
		t.Error("save allowed")
	}
	if _, err := w.Create("/b", ""); !errors.Is(err, ErrReadOnly) {
		t.Error("create allowed")
	}
	if err := w.Delete("/a.md"); !errors.Is(err, ErrReadOnly) {
		t.Error("delete allowed")
	}
	if _, err := w.Move("/a.md", "/c.md"); !errors.Is(err, ErrReadOnly) {
		t.Error("move allowed")
	}
	if err := w.DeleteFolder("/x"); !errors.Is(err, ErrReadOnly) {
		t.Error("folder delete allowed")
	}
}

func TestCreateFromTemplate(t *testing.T) {
	w, dir := open(t, config.Config{Templates: "templates"}, map[string]string{
		"templates/ADR.md": "---\ntags:\n  - ADR\n---\n**Datum:** {{date}}\n",
	})
	w.now = func() time.Time { return time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) }

	if refs := w.Templates(); len(refs) != 1 || refs[0].Path != "/templates/ADR.md" {
		t.Fatalf("templates = %+v", refs)
	}
	p, err := w.Create("/adr/ADR 3", "/templates/ADR.md")
	if err != nil || p != "/adr/ADR 3.md" {
		t.Fatalf("create = %q, %v", p, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "adr", "ADR 3.md"))
	if !strings.Contains(string(data), "# ADR 3") || !strings.Contains(string(data), "2026-12-14") {
		t.Errorf("created:\n%s", data)
	}
	if _, err := w.Create("/adr/ADR 3.md", ""); !errors.Is(err, ErrExists) {
		t.Errorf("create over existing: %v", err)
	}
	if tags := w.Tags(); len(tags) != 1 || tags[0].Count != 2 {
		t.Errorf("tags after create = %+v", tags)
	}
}

func TestMoveAndDeleteFolder(t *testing.T) {
	w, dir := open(t, config.Config{}, map[string]string{"a.md": "# A", "f/b.md": "# B"})
	if m, err := w.Move("/a.md", "/f/renamed"); err != nil || m.Path != "/f/renamed.md" {
		t.Fatalf("move note = %+v %v", m, err)
	}
	if _, err := w.Move("/f", "/g"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Page("/g/renamed.md"); err != nil {
		t.Errorf("after folder move: %v", err)
	}
	if err := w.DeleteFolder("/"); err == nil {
		t.Error("deleted the wiki root")
	}
	if err := w.DeleteFolder("/.."); err == nil {
		t.Error("deleted outside the wiki")
	}
	if err := w.DeleteFolder("/g"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "g")); !os.IsNotExist(err) {
		t.Error("folder still there")
	}
	if n := len(w.Tree().Folders); n != 0 {
		t.Errorf("tree still has %d folders", n)
	}
}

func TestEvents(t *testing.T) {
	w, dir := open(t, config.Config{}, map[string]string{"a.md": "# A"})
	ch := w.Subscribe()
	defer w.Unsubscribe(ch)

	if _, err := w.Create("/b", ""); err != nil {
		t.Fatal(err)
	}
	if e := <-ch; e.Type != EventTreeChanged || len(e.Paths) != 1 || e.Paths[0] != "/b.md" {
		t.Errorf("event after create = %+v", e)
	}

	os.WriteFile(filepath.Join(dir, "c.md"), []byte("# C"), 0o644)
	w.Sync()
	if e := <-ch; e.Paths[0] != "/c.md" {
		t.Errorf("event after sync = %+v", e)
	}
	// Nothing changed: no event
	w.Sync()
	select {
	case e := <-ch:
		t.Errorf("unexpected event %+v", e)
	default:
	}
}
