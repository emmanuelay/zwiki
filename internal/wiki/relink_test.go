package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/emmanuelay/zwiki/internal/config"
)

func TestMoveRewritesLinks(t *testing.T) {
	w, dir := open(t, config.Config{}, map[string]string{
		"README.md":              "# Home\n\n[Översikt](arkitektur/oversikt.md#databas) · [abs](/arkitektur/oversikt.md)\n\n```\n[code](arkitektur/oversikt.md)\n```\n",
		"arkitektur/oversikt.md": "# Översikt\n\n![diagram](../assets/c4.svg) [hem](../README.md) [sibling](ordlista.md) [gone](missing.md) [web](https://x.se/a.md)\n",
		"arkitektur/ordlista.md": "# Ordlista\n\nSee [the overview](oversikt.md \"title\") and [encoded](./Oversikt.md).\n",
		"tjanster/fus.md":        "# FUS\n\n[ref][o]\n\n[o]: ../arkitektur/oversikt.md\n",
		"assets/c4.svg":          "<svg/>",
	})
	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	// Rename and move a note into another folder, with a space in its name
	m, err := w.Move("/arkitektur/oversikt.md", "/design/System översikt.md")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(m.Updated)
	want := []string{"/README.md", "/arkitektur/ordlista.md", "/design/System översikt.md", "/tjanster/fus.md"}
	if !slices.Equal(m.Updated, want) {
		t.Errorf("updated = %v, want %v", m.Updated, want)
	}

	check := func(rel, wantText string) {
		t.Helper()
		if got := read(rel); got != wantText {
			t.Errorf("%s:\n got %q\nwant %q", rel, got, wantText)
		}
	}
	check("README.md", "# Home\n\n[Översikt](design/System%20översikt.md#databas) · [abs](/design/System%20översikt.md)\n\n```\n[code](arkitektur/oversikt.md)\n```\n")
	// Links out of the moved note follow it; the broken and external ones stay
	check("design/System översikt.md", "# Översikt\n\n![diagram](../assets/c4.svg) [hem](../README.md) [sibling](../arkitektur/ordlista.md) [gone](missing.md) [web](https://x.se/a.md)\n")
	check("arkitektur/ordlista.md", "# Ordlista\n\nSee [the overview](../design/System%20översikt.md \"title\") and [encoded](../design/System%20översikt.md).\n")
	check("tjanster/fus.md", "# FUS\n\n[ref][o]\n\n[o]: ../design/System%20översikt.md\n")

	// Backlinks still find the note, so the catalog saw the rewritten files
	page, err := w.Page("/design/System översikt.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Backlinks) != 3 {
		t.Errorf("backlinks after move = %+v", page.Backlinks)
	}

	// Moving a folder: links between notes inside it stay as they are
	if _, err := w.Move("/arkitektur", "/docs/arkitektur"); err != nil {
		t.Fatal(err)
	}
	check("docs/arkitektur/ordlista.md", "# Ordlista\n\nSee [the overview](../../design/System%20översikt.md \"title\") and [encoded](../../design/System%20översikt.md).\n")
	if broken := w.BrokenLinks(); len(broken) != 1 || broken[0].Target != "missing.md" {
		t.Errorf("broken links after moves = %+v", broken)
	}
}

func TestRelativePath(t *testing.T) {
	cases := []struct{ dir, target, want string }{
		{".", "a.md", "a.md"},
		{"", "x/a.md", "x/a.md"},
		{"x", "x/a.md", "a.md"},
		{"x/y", "a.md", "../../a.md"},
		{"x/y", "x/z/a.md", "../z/a.md"},
		{"x", "xy/a.md", "../xy/a.md"},
	}
	for _, c := range cases {
		if got := relativePath(c.dir, c.target); got != c.want {
			t.Errorf("relativePath(%q, %q) = %q, want %q", c.dir, c.target, got, c.want)
		}
	}
}
