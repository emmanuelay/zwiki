package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/emmanuelay/zwiki/internal/config"
	"github.com/emmanuelay/zwiki/internal/wiki"
)

var ui = fstest.MapFS{
	"index.html":    {Data: []byte("<!doctype html>zwiki ui")},
	"js/app.js":     {Data: []byte("// app")},
	"css/theme.css": {Data: []byte("/* theme */")},
}

type env struct {
	t       *testing.T
	h       http.Handler
	dir     string
	outside string
}

func setup(t *testing.T, cfg config.Config) *env {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "wiki")
	files := map[string]string{
		"README.md":           "# Start\n\nSee [[Other]].",
		"sub/other.md":        "---\ntags:\n  - Service\n---\n# Other",
		"assets/d.svg":        `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		".env":                "SECRET=1",
		".git/config":         "[core]",
		"templates/ADR.md":    "# {{title}}",
		"css/theme.css":       "/* wiki's own file, shadowed by the UI */",
		"../outside.md":       "# Outside",
		"../outside-dir/x.md": "# X",
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w, err := wiki.Open(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return &env{t: t, h: New(w, ui, Options{LocalOnly: true}), dir: dir, outside: base}
}

type req struct {
	method, path, body string
	header             map[string]string
}

func (e *env) do(r req) *httptest.ResponseRecorder {
	e.t.Helper()
	if r.method == "" {
		r.method = http.MethodGet
	}
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	hr := httptest.NewRequest(r.method, "http://localhost:1337"+r.path, body)
	if r.body != "" {
		hr.Header.Set("Content-Type", "application/json")
	}
	if r.method != http.MethodGet {
		hr.Header.Set("Origin", "http://localhost:1337")
	}
	for k, v := range r.header {
		if v == "" {
			hr.Header.Del(k)
		} else {
			hr.Header.Set(k, v)
		}
	}
	if host, ok := r.header["Host"]; ok {
		hr.Host = host
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, hr)
	return rr
}

func (e *env) expect(r req, status int) *httptest.ResponseRecorder {
	e.t.Helper()
	rr := e.do(r)
	if rr.Code != status {
		e.t.Errorf("%s %s: status %d, want %d; body %s", r.method, r.path, rr.Code, status, rr.Body.String())
	}
	return rr
}

func TestNoAccessOutsideTheWiki(t *testing.T) {
	e := setup(t, config.Config{})
	for _, p := range []string{
		"/api/notes/%2e%2e/outside.md",
		"/api/notes/..%2Foutside.md",
		"/api/notes/sub/%2e%2e/%2e%2e/outside.md",
		"/api/notes/.env",
		"/api/notes/.git/config",
		"/api/notes/assets/d.svg",
	} {
		rr := e.do(req{path: p})
		if rr.Code == http.StatusOK || strings.Contains(rr.Body.String(), "Outside") {
			t.Errorf("GET %s: %d %s", p, rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), e.outside) {
			t.Errorf("GET %s leaks the absolute path: %s", p, rr.Body.String())
		}
	}

	e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/../planted"}`}, http.StatusBadRequest)
	e.expect(req{method: "POST", path: "/api/folders", body: `{"path":"/../../evil"}`}, http.StatusBadRequest)
	e.expect(req{method: "DELETE", path: "/api/folders/%2e%2e"}, http.StatusBadRequest)
	e.expect(req{method: "POST", path: "/api/move", body: `{"from":"/README.md","to":"/../stolen.md"}`}, http.StatusBadRequest)
	for _, f := range []string{"planted.md", "evil", "stolen.md"} {
		if _, err := os.Stat(filepath.Join(e.outside, f)); err == nil {
			t.Errorf("%s was created outside the wiki", f)
		}
	}
	if _, err := os.Stat(filepath.Join(e.outside, "outside-dir", "x.md")); err != nil {
		t.Error("a file outside the wiki was deleted")
	}
}

func TestCrossSiteAndHostChecks(t *testing.T) {
	e := setup(t, config.Config{})
	evil := map[string]string{"Origin": "https://evil.example"}
	e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/x"}`, header: evil}, http.StatusForbidden)
	e.expect(req{method: "POST", path: "/api/diagram", body: "graph TD; A-->B", header: evil}, http.StatusForbidden)
	e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/x"}`,
		header: map[string]string{"Origin": "", "Sec-Fetch-Site": "cross-site"}}, http.StatusForbidden)
	// A "simple" cross-site form post can't send application/json
	e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/x"}`,
		header: map[string]string{"Content-Type": "text/plain"}}, http.StatusUnsupportedMediaType)
	// DNS rebinding: right IP, wrong name
	e.expect(req{path: "/api/tree", header: map[string]string{"Host": "evil.example:1337"}}, http.StatusForbidden)
	e.expect(req{path: "/api/tree", header: map[string]string{"Host": "127.0.0.1:1337"}}, http.StatusOK)

	if _, err := os.Stat(filepath.Join(e.dir, "x.md")); err == nil {
		t.Error("cross-site request created a note")
	}
	e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/x"}`}, http.StatusCreated)
}

func TestNoteLifecycle(t *testing.T) {
	e := setup(t, config.Config{Templates: "templates"})

	rr := e.expect(req{path: "/api/notes/sub/other.md"}, http.StatusOK)
	var page wiki.Page
	json.Unmarshal(rr.Body.Bytes(), &page)
	if page.Title != "Other" || len(page.Backlinks) != 1 || page.Version == "" {
		t.Fatalf("page = %+v", page)
	}

	save := func(version string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"content": "# Other, edited", "meta": page.Meta, "version": version})
		return e.do(req{method: "PUT", path: "/api/notes/sub/other.md", body: string(body)})
	}
	if rr := save(page.Version); rr.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rr.Code, rr.Body)
	}
	// Saving again from the old version is a conflict
	rr = save(page.Version)
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), `"code":"conflict"`) {
		t.Errorf("stale save: %d %s", rr.Code, rr.Body)
	}

	rr = e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/adr/ADR 1","template":"/templates/ADR.md"}`}, http.StatusCreated)
	if !strings.Contains(rr.Body.String(), `"/adr/ADR 1.md"`) {
		t.Errorf("create: %s", rr.Body)
	}
	rr = e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/adr/ADR 1"}`}, http.StatusConflict)
	if !strings.Contains(rr.Body.String(), `"code":"exists"`) {
		t.Errorf("create existing: %s", rr.Body)
	}
	e.expect(req{method: "POST", path: "/api/move", body: `{"from":"/adr/ADR 1.md","to":"/adr/ADR 2"}`}, http.StatusOK)
	e.expect(req{method: "DELETE", path: "/api/notes/adr/ADR%202.md"}, http.StatusNoContent)
	e.expect(req{method: "DELETE", path: "/api/folders/adr"}, http.StatusNoContent)
	e.expect(req{path: "/api/notes/adr/ADR%202.md"}, http.StatusNotFound)

	rr = e.expect(req{path: "/api/search?q=edited"}, http.StatusOK)
	if !strings.Contains(rr.Body.String(), "/sub/other.md") {
		t.Errorf("search: %s", rr.Body)
	}
	rr = e.expect(req{path: "/api/tags"}, http.StatusOK)
	if !strings.Contains(rr.Body.String(), `"tag":"Service"`) {
		t.Errorf("tags: %s", rr.Body)
	}
	e.expect(req{path: "/api/links/broken"}, http.StatusOK)
	e.expect(req{path: "/api/templates"}, http.StatusOK)
	e.expect(req{path: "/api/nope"}, http.StatusNotFound)
}

func TestReadOnly(t *testing.T) {
	e := setup(t, config.Config{ReadOnly: true})
	rr := e.expect(req{path: "/api/config"}, http.StatusOK)
	if !strings.Contains(rr.Body.String(), `"readOnly":true`) {
		t.Errorf("config: %s", rr.Body)
	}
	e.expect(req{method: "PUT", path: "/api/notes/README.md", body: `{"content":"x"}`}, http.StatusForbidden)
	e.expect(req{method: "POST", path: "/api/notes", body: `{"path":"/x"}`}, http.StatusForbidden)
	e.expect(req{method: "DELETE", path: "/api/notes/README.md"}, http.StatusForbidden)
	// Rendering diagrams is still fine
	e.expect(req{method: "POST", path: "/api/diagram", body: "graph TD\n  A-->B"}, http.StatusOK)
}

func TestStatic(t *testing.T) {
	e := setup(t, config.Config{})

	rr := e.expect(req{path: "/"}, http.StatusOK)
	if !strings.Contains(rr.Body.String(), "zwiki ui") || !strings.Contains(rr.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("index: %s %v", rr.Body, rr.Header())
	}
	if rr := e.expect(req{path: "/css/theme.css"}, http.StatusOK); !strings.Contains(rr.Body.String(), "/* theme */") {
		t.Error("UI should win over a wiki file with the same path")
	}

	rr = e.expect(req{path: "/assets/d.svg"}, http.StatusOK)
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || strings.Contains(csp, "script-src 'self'") {
		t.Errorf("wiki files must be sandboxed, CSP = %q", csp)
	}

	// Opening a note's URL in the browser loads the UI
	rr = e.expect(req{path: "/sub/other.md", header: map[string]string{"Sec-Fetch-Mode": "navigate"}}, http.StatusOK)
	if !strings.Contains(rr.Body.String(), "zwiki ui") {
		t.Errorf("note URL: %s", rr.Body)
	}

	for _, p := range []string{"/.env", "/.git/config", "/assets/", "/sub", "/missing.png"} {
		e.expect(req{path: p}, http.StatusNotFound)
	}
	// ".." is cleaned by a redirect, to a path that is then refused
	if rr := e.do(req{path: "/assets/../.env"}); rr.Code == http.StatusOK {
		t.Errorf("/assets/../.env served: %s", rr.Body)
	}
}

func TestDiagram(t *testing.T) {
	e := setup(t, config.Config{})
	rr := e.expect(req{method: "POST", path: "/api/diagram?theme=dark", body: "graph TD\n  A-->B"}, http.StatusOK)
	if ct := rr.Header().Get("Content-Type"); ct != "image/svg+xml" || !strings.Contains(rr.Body.String(), "#2c2c2e") {
		t.Errorf("dark diagram: %s %s", ct, rr.Body.String()[:min(200, rr.Body.Len())])
	}
	rr = e.expect(req{method: "POST", path: "/api/diagram", body: "graph TD\n  A --> "}, http.StatusUnprocessableEntity)
	if !strings.Contains(rr.Body.String(), "line 2") {
		t.Errorf("diagram error should say where the problem is: %q", rr.Body)
	}
	e.expect(req{method: "POST", path: "/api/diagram", body: strings.Repeat("x", 300<<10)}, http.StatusRequestEntityTooLarge)
}
