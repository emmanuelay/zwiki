package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmanuelay/zwiki/internal/render"
	"github.com/emmanuelay/zwiki/internal/vault"
)

func setup(t *testing.T, files map[string]string) (*Catalog, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		write(t, dir, name, content)
	}
	v, err := vault.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	c := New(v, render.New())
	if _, err := c.Sync(); err != nil {
		t.Fatal(err)
	}
	return c, dir
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

var wiki = map[string]string{
	"README.md":                  "# Start\n\nSee [[File Upload Service]] and [ADR](adr/adr.md) and [[Nowhere]].",
	"tjanster/fus/README.md":     "---\ntags:\n  - Service\n---\n# File Upload Service\n\nBack to [start](../../README.md).",
	"tjanster/ams/README.md":     "---\ntags: Service, Auth\n---\n# Access Management Service\n",
	"adr/adr.md":                 "---\ntitle: ADR index\n---\n[one](ADR 2.md) [[adr 10]]",
	"adr/ADR 2.md":               "# Two",
	"adr/ADR 10.md":              "# Ten",
	"empty/.keep":                "",
	"notes.txt":                  "not a note",
	".hidden/secret.md":          "# Secret",
	"node_modules/pkg/readme.md": "# Dep",
}

func TestSyncAndTree(t *testing.T) {
	c, _ := setup(t, wiki)
	if n := len(c.Notes()); n != 6 {
		t.Fatalf("notes = %d, want 6", n)
	}
	tree := c.Tree()
	var names []string
	for _, f := range tree.Folders {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "adr,empty,tjanster" {
		t.Errorf("folders = %v", names)
	}
	var adr []string
	for _, n := range tree.Folders[0].Notes {
		adr = append(adr, n.Label)
	}
	// Natural order by label; the frontmatter title is the label for adr.md
	if strings.Join(adr, ",") != "ADR 2,ADR 10,ADR index" {
		t.Errorf("adr notes = %v", adr)
	}
	readme := tree.Notes[0]
	if readme.Path != "/README.md" || readme.Title != "Start" || readme.Label != "README" {
		t.Errorf("readme = %+v", readme)
	}
}

func TestTags(t *testing.T) {
	c, _ := setup(t, wiki)
	tags := c.Tags()
	if len(tags) != 2 || tags[0].Tag != "Service" || tags[0].Count != 2 || tags[1].Tag != "Auth" {
		t.Errorf("tags = %+v", tags)
	}
}

func TestResolve(t *testing.T) {
	c, _ := setup(t, wiki)
	cases := []struct{ name, want string }{
		{"File Upload Service", "tjanster/fus/README.md"}, // title
		{"adr 10", "adr/ADR 10.md"},                       // file name, any case
		{"adr/adr", "adr/adr.md"},                         // path
		{"/adr/adr.md", "adr/adr.md"},
		{"ADR index", "adr/adr.md"},
	}
	for _, tc := range cases {
		if got, _ := c.ResolveName(tc.name); got != tc.want {
			t.Errorf("ResolveName(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got, ok := c.ResolvePath("../../README.md", "tjanster/fus/README.md"); !ok || got != "README.md" {
		t.Errorf("ResolvePath relative = %q %v", got, ok)
	}
	if got, ok := c.ResolvePath("adr 2.md", "adr/adr.md"); !ok || got != "adr/ADR 2.md" {
		t.Errorf("ResolvePath case-insensitive = %q %v", got, ok)
	}
	if _, ok := c.ResolvePath("../../../etc/x.md", "adr/adr.md"); ok {
		t.Error("ResolvePath escaped the wiki")
	}
}

func TestBacklinksAndBrokenLinks(t *testing.T) {
	c, _ := setup(t, wiki)
	back := c.Backlinks("README.md")
	if len(back) != 1 || back[0].Path != "/tjanster/fus/README.md" {
		t.Errorf("backlinks = %+v", back)
	}
	back = c.Backlinks("adr/ADR 10.md")
	if len(back) != 1 || back[0].Title != "ADR index" {
		t.Errorf("backlinks = %+v", back)
	}
	broken := c.BrokenLinks()
	if len(broken) != 1 || broken[0].Target != "Nowhere" || broken[0].From.Path != "/README.md" {
		t.Errorf("broken = %+v", broken)
	}
}

func TestSyncReportsChanges(t *testing.T) {
	c, dir := setup(t, wiki)
	write(t, dir, "new.md", "# New")
	os.Remove(filepath.Join(dir, "adr", "ADR 2.md"))
	// Make sure the modification time moves even on coarse filesystems
	p := filepath.Join(dir, "README.md")
	os.WriteFile(p, []byte("# Start again"), 0o644)
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(p, later, later)
	os.MkdirAll(filepath.Join(dir, "fresh"), 0o755)

	ch, err := c.Sync()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ch.Added, ",") != "new.md" || strings.Join(ch.Updated, ",") != "README.md" ||
		strings.Join(ch.Removed, ",") != "adr/ADR 2.md" || !ch.Folders {
		t.Errorf("changes = %+v", ch)
	}
	if e, _ := c.Get("README.md"); e.Title != "Start again" {
		t.Errorf("title after sync = %q", e.Title)
	}
	if ch, _ := c.Sync(); !ch.Empty() {
		t.Errorf("second sync = %+v, want no changes", ch)
	}
}

func TestVersionChangesWithContent(t *testing.T) {
	c, dir := setup(t, wiki)
	before, _ := c.Get("adr/ADR 2.md")
	write(t, dir, "adr/ADR 2.md", "# Two, edited")
	after, ok := c.Refresh("adr/ADR 2.md")
	if !ok || after.Version == before.Version || after.Title != "Two, edited" {
		t.Errorf("before %+v after %+v", before.Version, after)
	}
}

func TestNaturalLess(t *testing.T) {
	for _, pair := range [][2]string{{"a2", "a10"}, {"ADR 2", "adr 10"}, {"1", "a"}, {"x007", "x8"}, {"b", "bb"}} {
		if !naturalLess(pair[0], pair[1]) || naturalLess(pair[1], pair[0]) {
			t.Errorf("naturalLess(%q, %q) wrong", pair[0], pair[1])
		}
	}
}
