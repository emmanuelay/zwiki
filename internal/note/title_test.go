package note

import (
	"strings"
	"testing"

	"time"
)

func TestDocumentTitle(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]string
		body string
		want string
	}{
		{"frontmatter wins", map[string]string{"title": "From meta"}, "# From heading\n", "From meta"},
		{"first heading", nil, "intro\n\n# File Upload Service\n\n# Second\n", "File Upload Service"},
		{"skips h2", nil, "## Not this\n# This one\n", "This one"},
		{"closing hashes", nil, "# Title ##\n", "Title"},
		{"inline markdown", nil, "# `POST` **api** [docs](x.md) [[Page|alias]]\n", "POST api docs alias"},
		{"ignores code fences", nil, "```bash\n# comment\n```\n# Real\n", "Real"},
		{"needs a space", nil, "#hashtag\n", "README"},
		{"no heading", nil, "just text\n", "README"},
		{"blank frontmatter title", map[string]string{"title": "  "}, "# Heading\n", "Heading"},
	}

	for _, c := range cases {
		if got := documentTitle(c.meta, []byte(c.body), "README"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseTitleAndBrokenFrontmatter(t *testing.T) {
	n, err := Parse([]byte("---\ntitle: [unclosed\n---\n# Heading\n"), "dir/My note.md")
	if err == nil {
		t.Error("expected a frontmatter error")
	}
	if n.Title != "My note" && n.Title != "Heading" {
		t.Errorf("title = %q", n.Title)
	}
	n, _ = Parse([]byte("body only\n"), "dir/My note.md")
	if n.Title != "My note" {
		t.Errorf("title = %q, want filename", n.Title)
	}
}

func TestNewAndTemplate(t *testing.T) {
	if got := string(New("Meeting notes")); got != "# Meeting notes\n" {
		t.Errorf("New = %q", got)
	}
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

	got := string(FromTemplate([]byte("---\ntags:\n  - ADR\n---\nDatum: {{date}}\n"), "ADR 1", now))
	if !strings.Contains(got, "# ADR 1\n\nDatum: 2026-12-14") || !strings.HasPrefix(got, "---\ntags:") {
		t.Errorf("template without heading:\n%s", got)
	}
	got = string(FromTemplate([]byte("# {{title}}\n\n## Kontext\n"), "ADR 2", now))
	if got != "# ADR 2\n\n## Kontext\n" {
		t.Errorf("template with heading = %q", got)
	}
}
