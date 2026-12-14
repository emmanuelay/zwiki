package nodes

import (
	"strings"
	"testing"

	"github.com/emmanuelay/zwiki/models"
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

func TestCreateNodeStartsWithHeading(t *testing.T) {
	repo := NewFileSystemRepository(t.TempDir())
	ctx := t.Context()

	if err := repo.CreateNode(ctx, "/notes/Meeting notes.md", models.Node{}); err != nil {
		t.Fatal(err)
	}
	node, err := repo.GetNode(ctx, "/notes/Meeting notes.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := node.Meta["title"]; ok {
		t.Errorf("new note should have no frontmatter title, got meta %v", node.Meta)
	}
	if node.Title != "Meeting notes" {
		t.Errorf("title = %q, want %q", node.Title, "Meeting notes")
	}
	if strings.TrimSpace(node.Content) != "# Meeting notes" {
		t.Errorf("content = %q", node.Content)
	}
}
