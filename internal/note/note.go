// Package note parses and writes zwiki's markdown notes. It does no I/O:
// callers hand it bytes and get bytes back.
package note

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v2"
)

// Note is a parsed markdown file.
type Note struct {
	// Meta is the frontmatter flattened to strings, as the editor shows it.
	// Lists are joined with ", "; see frontmatter.go.
	Meta map[string]string
	// Tags from the frontmatter "tags" key (a YAML list or a comma string).
	Tags []string
	// Title: frontmatter title, else first "# heading", else the filename.
	Title string
	// Body is the markdown after the frontmatter, trimmed.
	Body string
}

// Parse reads a note. name is its file name, used as the title of last
// resort. Broken frontmatter is not fatal: the whole file is treated as the
// body and the error is returned alongside a usable Note.
func Parse(data []byte, name string) (Note, error) {
	filename := strings.TrimSuffix(path.Base(name), path.Ext(name))
	fields, body, err := parseFrontmatter(data)
	if err != nil {
		body := strings.TrimSpace(string(data))
		return Note{Meta: map[string]string{}, Title: documentTitle(nil, []byte(body), filename), Body: body}, err
	}
	meta := metaFromFields(fields)
	return Note{
		Meta:  meta,
		Tags:  tagsFromFields(fields),
		Title: documentTitle(meta, body, filename),
		Body:  strings.TrimSpace(string(body)),
	}, nil
}

// Update produces the new file contents for an edit. Frontmatter is merged
// into the original's, so YAML types, key order and untouched values survive.
func Update(original []byte, meta map[string]string, body string) ([]byte, error) {
	var fields yaml.MapSlice
	if original != nil {
		if f, _, err := parseFrontmatter(original); err == nil {
			fields = f
		}
	}
	return renderDocument(mergeFrontmatter(fields, meta), body)
}

// New is the content of a fresh note: a heading with its name, which is also
// how its title is found, so renaming it is just editing that line.
func New(name string) []byte {
	return []byte("# " + name + "\n")
}

// FromTemplate fills a template for a new note. It replaces {{title}} and
// {{date}} (YYYY-MM-DD); if the template has no heading of its own, the
// title heading is added after any frontmatter.
func FromTemplate(tpl []byte, name string, now time.Time) []byte {
	s := strings.NewReplacer("{{title}}", name, "{{ title }}", name,
		"{{date}}", now.Format("2006-01-02"), "{{ date }}", now.Format("2006-01-02")).Replace(string(tpl))
	fields, body, err := parseFrontmatter([]byte(s))
	if err != nil || firstHeading(body) != "" {
		return []byte(s)
	}
	out, err := renderDocument(fields, "# "+name+"\n\n"+strings.TrimLeft(string(body), "\n"))
	if err != nil {
		return []byte(s)
	}
	return out
}

func tagsFromFields(fields yaml.MapSlice) []string {
	for _, item := range fields {
		if fmt.Sprint(item.Key) != "tags" {
			continue
		}
		var tags []string
		for _, t := range splitList(metaString(item.Value)) {
			if s := fmt.Sprint(t); !slices.Contains(tags, s) {
				tags = append(tags, s)
			}
		}
		return tags
	}
	return nil
}
