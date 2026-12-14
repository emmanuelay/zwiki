package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmanuelay/zwiki/internal/config"
	"github.com/emmanuelay/zwiki/internal/wiki"
	"github.com/emmanuelay/zwiki/web"
)

func TestSite(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"README.md":           "# Start\n\nSee [[Other note]] and ![logo](assets/logo.svg) and <img src=\"/assets/logo.svg\">.",
		"sub/Other note.md":   "# Other note\n\n[Back](../README.md#start)\n\n```mermaid\ngraph TD\n  A-->B\n```\n",
		"assets/logo.svg":     "<svg xmlns=\"http://www.w3.org/2000/svg\"/>",
		".git/config":         "secret",
		"node_modules/x/y.md": "# dep",
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	w, err := wiki.Open(dir, config.Config{Title: "Test wiki"})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	out := filepath.Join(t.TempDir(), "site")
	n, err := Site(w, web.Files, out)
	if err != nil || n != 2 {
		t.Fatalf("Site = %d, %v", n, err)
	}

	read := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil {
			t.Fatalf("missing %s", rel)
		}
		return string(data)
	}
	readme := read("README.html")
	for _, want := range []string{
		`href="sub/Other%20note.html"`, // wiki-link, relative
		`src="assets/logo.svg"`,        // relative image
		`<title>Start — Test wiki</title>`,
		`_zwiki/site.css`,
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.html lacks %s", want)
		}
	}
	other := read("sub/Other note.html")
	for _, want := range []string{`href="../README.html#start"`, `data:image/svg+xml;base64,`, `href="../_zwiki/site.css"`, "Linked from"} {
		if !strings.Contains(other, want) {
			t.Errorf("Other note.html lacks %s", want)
		}
	}
	read("assets/logo.svg")
	read("_zwiki/site.js")
	if index := read("index.html"); !strings.Contains(index, `url=README.html`) {
		t.Errorf("index.html should redirect to the README: %s", index)
	}
	for _, absent := range []string{".git/config", "node_modules/x/y.html"} {
		if _, err := os.Stat(filepath.Join(out, absent)); err == nil {
			t.Errorf("%s should not be exported", absent)
		}
	}

	if _, err := Site(w, web.Files, out); err == nil {
		t.Error("exporting into a non-empty folder should fail")
	}
}
