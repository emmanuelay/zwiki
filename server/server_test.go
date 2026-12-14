package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/emmanuelay/zwiki/nodes"
	"github.com/emmanuelay/zwiki/search"
	"github.com/emmanuelay/zwiki/server"
)

func initApi() *server.Api {
	repo := nodes.NewFileSystemRepository("../tests/")
	searchIndex, _ := search.NewIndex()
	api := server.NewApi(8080, "../tests/", repo, searchIndex, nil)
	return api
}

func TestGetAll(t *testing.T) {
	api := initApi()
	req, err := http.NewRequest("GET", "/api/all", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(api.GetAll)
	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v", status, http.StatusOK)
	}
}

func TestGetNode(t *testing.T) {
	api := initApi()
	req, err := http.NewRequest("GET", "/api/get?node=/index.md", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(api.GetNode)
	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v", status, http.StatusOK)
	}

	var response struct {
		Data struct {
			Id      string `json:"id"`
			Path    string `json:"path"`
			Title   string `json:"title"`
			Content string `json:"content"`
		} `json:"data"`
		Status string `json:"status"`
	}

	decoder := json.NewDecoder(rr.Body)
	if err := decoder.Decode(&response); err != nil {
		t.Fatal(err)
	}

	expectedBody := "# Welcome to the Wiki\n\nThis is the main entry point. From here you can navigate to different topics using the sidebar.\n\n## Getting Started\n\n- Browse the table of contents on the left\n- Click on any note to view its content\n- Use the edit button to make changes\n\n## Quick Links\n\n- Check out the [[todo]] for what's next\n- Browse [[Code Snippets]] for useful examples\n- Read about [[Go Patterns]] for architecture guidance"
	if !strings.EqualFold(response.Data.Content, expectedBody) {
		t.Errorf("Expected '%s', got '%s'", expectedBody, response.Data.Content)
	}

	expectedStatus := "getNode"
	if !strings.EqualFold(response.Status, expectedStatus) {
		t.Errorf("Expected '%s', got '%s'", expectedStatus, response.Status)
	}
}

func TestStaticHandler(t *testing.T) {
	ui := fstest.MapFS{
		"index.html":    {Data: []byte("ui-index")},
		"js/script.js":  {Data: []byte("ui-script")},
		"css/style.css": {Data: []byte("ui-style")},
	}
	wiki := fstest.MapFS{
		"assets/diagram.svg": {Data: []byte("<svg/>")},
		"js/script.js":       {Data: []byte("wiki-script")},
		".git/config":        {Data: []byte("secret")},
		".env":               {Data: []byte("secret")},
		"notes/note.md":      {Data: []byte("# note")},
	}
	handler := server.StaticHandler(ui, wiki)

	cases := []struct {
		path string
		code int
		body string
	}{
		{"/", 200, "ui-index"},
		{"/assets/diagram.svg", 200, "<svg/>"},
		{"/js/script.js", 200, "ui-script"}, // UI wins over wiki
		{"/notes/note.md", 200, "# note"},
		{"/.git/config", 404, ""},
		{"/.env", 404, ""},
		{"/assets/../.env", 404, ""},
		{"/assets/", 404, ""}, // no directory listing of wiki folders
		{"/missing.png", 404, ""},
	}

	for _, c := range cases {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest("GET", c.path, nil))
		if rr.Code != c.code {
			t.Errorf("%s: got status %d, want %d", c.path, rr.Code, c.code)
			continue
		}
		if c.body != "" && rr.Body.String() != c.body {
			t.Errorf("%s: got body %q, want %q", c.path, rr.Body.String(), c.body)
		}
	}
}

func TestRenderDiagram(t *testing.T) {
	api := initApi()
	handler := http.HandlerFunc(api.RenderDiagramHandler)

	post := func(theme, body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/diagram?theme="+theme, strings.NewReader(body))
		handler.ServeHTTP(rr, req)
		return rr
	}

	er := "erDiagram\n  patient ||..o{ document : personnummer\n  patient {\n    text personnummer PK\n  }\n"

	rr := post("light", er)
	if rr.Code != http.StatusOK {
		t.Fatalf("light: status %d: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("content type = %q", ct)
	}
	light := rr.Body.String()
	if !strings.HasPrefix(strings.TrimSpace(light), "<svg") || !strings.Contains(light, "personnummer") {
		t.Errorf("unexpected SVG: %.200s", light)
	}
	if !strings.Contains(light, "#f5f5f7") {
		t.Error("light SVG should use the zwiki light palette")
	}

	dark := post("dark", er).Body.String()
	if !strings.Contains(dark, "#2c2c2e") {
		t.Error("dark SVG should use the zwiki dark palette")
	}

	bad := post("light", "graph TD\n  A --> ")
	if bad.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid diagram: status %d, want 422", bad.Code)
	}
	if !strings.Contains(bad.Body.String(), "line 2") {
		t.Errorf("error should say where the problem is, got %q", bad.Body.String())
	}

	huge := post("light", "graph TD\n"+strings.Repeat("A-->B\n", 60000))
	if huge.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("huge diagram: status %d, want 413", huge.Code)
	}
}
