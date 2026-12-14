package render

import (
	"path"
	"strings"
	"testing"
)

// fakeResolver knows a fixed set of notes.
type fakeResolver map[string]string // name or path -> note path

func (f fakeResolver) ResolvePath(target, from string) (string, bool) {
	p := strings.TrimPrefix(target, "/")
	if !strings.HasPrefix(target, "/") {
		p = strings.TrimPrefix(path.Join(path.Dir("/"+from), target), "/")
	}
	for _, v := range f {
		if strings.EqualFold(v, p) {
			return v, true
		}
	}
	return "", false
}

func (f fakeResolver) ResolveName(name string) (string, bool) {
	p, ok := f[strings.ToLower(name)]
	return p, ok
}

var notes = fakeResolver{
	"file upload service": "tjanster/file-upload-service/README.md",
	"adr":                 "adr/adr.md",
	"x":                   "adr/261214 x.md",
}

func render(t *testing.T, md, from string) Result {
	t.Helper()
	return New().Render([]byte(md), from, notes, nil)
}

func TestHeadingsGetStableIDs(t *testing.T) {
	res := render(t, "# 1. Syfte och omfattning\n## Åtkomst & `API`\n## Åtkomst & `API`\n```\n# not a heading\n```\n", "a.md")
	want := []Heading{
		{1, "1. Syfte och omfattning", "1-syfte-och-omfattning"},
		{2, "Åtkomst & API", "åtkomst--api"},
		{2, "Åtkomst & API", "åtkomst--api-1"},
	}
	if len(res.Headings) != len(want) {
		t.Fatalf("headings = %+v", res.Headings)
	}
	for i, h := range want {
		if res.Headings[i] != h {
			t.Errorf("heading %d = %+v, want %+v", i, res.Headings[i], h)
		}
		if !strings.Contains(res.HTML, `id="`+h.ID+`"`) {
			t.Errorf("html lacks id %q:\n%s", h.ID, res.HTML)
		}
	}
}

func TestWikiLinks(t *testing.T) {
	res := render(t, "See [[File Upload Service]], [[adr|the ADRs]], [[adr#Kontext]] and [[Missing]].", "README.md")
	for _, want := range []string{
		`href="/tjanster/file-upload-service/README.md"`,
		`data-path="/tjanster/file-upload-service/README.md"`,
		`>the ADRs</a>`,
		`href="/adr/adr.md#kontext"`,
		`data-missing="Missing"`,
	} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("missing %s in\n%s", want, res.HTML)
		}
	}
	if len(res.Links) != 4 || res.Links[3].Target != "" {
		t.Errorf("links = %+v", res.Links)
	}
}

func TestRelativeLinksAndImages(t *testing.T) {
	res := render(t, "[x](261214%20x.md#beslut) [up](../adr/adr.md) [web](https://example.com/a.md) ![d](img/d.svg) ![r](/assets/r.svg) [gone](nope.md)", "adr/adr.md")
	for _, want := range []string{
		`href="/adr/261214%20x.md#beslut"`,
		`data-path="/adr/261214 x.md"`,
		`data-anchor="beslut"`,
		`href="/adr/adr.md"`,
		`href="https://example.com/a.md"`,
		`target="_blank"`,
		`src="/adr/img/d.svg"`,
		`src="/assets/r.svg"`,
		`class="broken-link"`,
	} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("missing %s in\n%s", want, res.HTML)
		}
	}
}

func TestSanitises(t *testing.T) {
	res := render(t, "<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n[a](javascript:alert(1))\n\n<details><summary>More</summary>Hidden</details>\n\n- [x] done\n\n```mermaid\nerDiagram\n```", "a.md")
	for _, bad := range []string{"<script", "onerror", "javascript:"} {
		if strings.Contains(res.HTML, bad) {
			t.Errorf("unsanitised %q in\n%s", bad, res.HTML)
		}
	}
	for _, want := range []string{"<details>", "<summary>", `type="checkbox"`, `class="language-mermaid"`} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("missing %s in\n%s", want, res.HTML)
		}
	}
}

func TestLinksExtraction(t *testing.T) {
	links := New().Links([]byte("[[A]] [b](b.md#x) [c](https://c.md) ![[img.png]] `[[code]]`"))
	if len(links) != 2 || !links[0].Wiki || links[0].Target != "A" || links[1].Wiki || links[1].Target != "b.md" {
		t.Errorf("links = %+v", links)
	}
}
