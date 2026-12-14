package note

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

const listDoc = `---
tags:
  - Architecture
  - Authorization
  - Access-Management-Service
---
# Auktorisering

Body text.
`

// fileDoc round-trips one file through Parse and Update, the way the wiki
// service does on load and save.
type fileDoc struct{ path string }

type testNode struct {
	Meta    map[string]string
	Content string
}

func (d *fileDoc) GetNode(_ context.Context, _ string) (testNode, error) {
	data, err := os.ReadFile(d.path)
	if err != nil {
		return testNode{}, err
	}
	n, err := Parse(data, d.path)
	return testNode{Meta: n.Meta, Content: n.Body}, err
}

func (d *fileDoc) UpdateNode(_ context.Context, _ string, n testNode) error {
	original, _ := os.ReadFile(d.path)
	out, err := Update(original, n.Meta, n.Content)
	if err != nil {
		return err
	}
	return os.WriteFile(d.path, out, 0o644)
}

func writeDoc(t *testing.T, content string) (*fileDoc, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return &fileDoc{path: path}, path
}

func readFields(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fields, _, err := parseFrontmatter(data)
	if err != nil {
		t.Fatalf("written file has invalid frontmatter: %v\n%s", err, data)
	}
	m := map[string]any{}
	for _, item := range fields {
		m[item.Key.(string)] = item.Value
	}
	return m
}

func assertList(t *testing.T, got any, want ...string) {
	t.Helper()
	list, ok := got.([]any)
	if !ok {
		t.Fatalf("expected a YAML list, got %T %#v", got, got)
	}
	if len(list) != len(want) {
		t.Fatalf("list = %v, want %v", list, want)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Fatalf("list = %v, want %v", list, want)
		}
	}
}

func TestReadListTags(t *testing.T) {
	repo, _ := writeDoc(t, listDoc)

	node, err := repo.GetNode(context.Background(), "/doc.md")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := node.Meta["tags"], "Architecture, Authorization, Access-Management-Service"; got != want {
		t.Errorf("tags = %q, want %q", got, want)
	}

	n, _ := Parse([]byte(listDoc), "doc.md")
	if len(n.Tags) != 3 || n.Tags[0] != "Architecture" || n.Tags[2] != "Access-Management-Service" {
		t.Errorf("Tags = %v", n.Tags)
	}
}

func TestReadCommaStringTags(t *testing.T) {
	repo, _ := writeDoc(t, "---\ntags: a, b\n---\nbody\n")
	node, err := repo.GetNode(context.Background(), "/doc.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := node.Meta["tags"]; got != "a, b" {
		t.Errorf("tags = %q, want %q", got, "a, b")
	}
}

func TestSaveUnchangedKeepsList(t *testing.T) {
	repo, path := writeDoc(t, listDoc)
	ctx := context.Background()

	node, _ := repo.GetNode(ctx, "/doc.md")
	if err := repo.UpdateNode(ctx, "/doc.md", node); err != nil {
		t.Fatal(err)
	}

	assertList(t, readFields(t, path)["tags"], "Architecture", "Authorization", "Access-Management-Service")
}

func TestSaveEditedTagsStaysList(t *testing.T) {
	repo, path := writeDoc(t, listDoc)
	ctx := context.Background()

	node, _ := repo.GetNode(ctx, "/doc.md")
	node.Meta["tags"] = "Architecture, Security"
	if err := repo.UpdateNode(ctx, "/doc.md", node); err != nil {
		t.Fatal(err)
	}

	assertList(t, readFields(t, path)["tags"], "Architecture", "Security")
}

func TestSaveNewTagsWrittenAsList(t *testing.T) {
	repo, path := writeDoc(t, "# No frontmatter\n")
	ctx := context.Background()

	err := repo.UpdateNode(ctx, "/doc.md", testNode{
		Content: "# No frontmatter",
		Meta:    map[string]string{"tags": "one, two"},
	})
	if err != nil {
		t.Fatal(err)
	}

	assertList(t, readFields(t, path)["tags"], "one", "two")
}

func TestSaveCommaStringTagsStaysString(t *testing.T) {
	repo, path := writeDoc(t, "---\ntags: a, b\n---\nbody\n")
	ctx := context.Background()

	node, _ := repo.GetNode(ctx, "/doc.md")
	node.Meta["tags"] = "a, b, c"
	if err := repo.UpdateNode(ctx, "/doc.md", node); err != nil {
		t.Fatal(err)
	}

	if got := readFields(t, path)["tags"]; got != "a, b, c" {
		t.Errorf("tags = %#v, want string %q", got, "a, b, c")
	}
}

func TestSavePreservesOrderTypesAndQuoting(t *testing.T) {
	doc := "---\ntitle: ADR 1\nversion: 3\nowner:\n  name: Team\ntags:\n  - x\n---\nbody\n"
	repo, path := writeDoc(t, doc)
	ctx := context.Background()

	node, _ := repo.GetNode(ctx, "/doc.md")
	node.Meta["title"] = "Beslut: databas #1" // needs quoting in YAML
	if err := repo.UpdateNode(ctx, "/doc.md", node); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	fields, body, err := parseFrontmatter(data)
	if err != nil {
		t.Fatalf("invalid frontmatter: %v\n%s", err, data)
	}

	var keys []string
	for _, item := range fields {
		keys = append(keys, item.Key.(string))
	}
	if want := []string{"title", "version", "owner", "tags"}; len(keys) != 4 || keys[0] != want[0] || keys[1] != want[1] || keys[2] != want[2] || keys[3] != want[3] {
		t.Errorf("key order = %v, want %v", keys, want)
	}

	m := readFields(t, path)
	if m["title"] != "Beslut: databas #1" {
		t.Errorf("title = %#v", m["title"])
	}
	if m["version"] != 3 {
		t.Errorf("version = %#v, want int 3 (type preserved)", m["version"])
	}
	if metaString(m["owner"]) != "name: Team" {
		t.Errorf("owner = %#v, want nested object preserved", m["owner"])
	}
	assertList(t, m["tags"], "x")
	if string(body) != "body\n" && string(body) != "body" {
		t.Errorf("body = %q", body)
	}
}

func TestSaveRemovedKeyIsDropped(t *testing.T) {
	repo, path := writeDoc(t, "---\ntitle: T\ntags:\n  - a\n---\nbody\n")
	ctx := context.Background()

	node, _ := repo.GetNode(ctx, "/doc.md")
	delete(node.Meta, "tags")
	if err := repo.UpdateNode(ctx, "/doc.md", node); err != nil {
		t.Fatal(err)
	}

	if _, ok := readFields(t, path)["tags"]; ok {
		t.Error("tags should have been removed")
	}
}
