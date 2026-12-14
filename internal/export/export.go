// Package export writes a wiki as a static HTML site: one page per note,
// with the sidebar, links between notes, images and diagrams, that works
// from any web server or straight from disk (file://).
package export

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/emmanuelay/zwiki/internal/catalog"
	"github.com/emmanuelay/zwiki/internal/render"
	"github.com/emmanuelay/zwiki/internal/wiki"
)

//go:embed page.html
var pageHTML string

//go:embed site.css
var siteCSS string

var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

// Site exports w to the folder out, which must be empty or not exist.
// ui is the web UI's files, for styles and syntax highlighting.
// It returns the number of notes written.
func Site(w *wiki.Wiki, ui fs.FS, out string) (int, error) {
	if err := prepareOut(out); err != nil {
		return 0, err
	}

	// Shared assets
	var css bytes.Buffer
	for _, name := range []string{"css/theme.css", "css/viewer.css", "vendor/highlight/github.min.css"} {
		data, err := fs.ReadFile(ui, name)
		if err != nil {
			return 0, err
		}
		css.Write(data)
		css.WriteString("\n")
	}
	darkCSS, err := fs.ReadFile(ui, "vendor/highlight/github-dark.min.css")
	if err != nil {
		return 0, err
	}
	css.WriteString("@media (prefers-color-scheme: dark) {\n")
	css.Write(darkCSS)
	css.WriteString("\n}\n")
	css.WriteString(siteCSS)
	if err := writeFile(out, "_zwiki/site.css", css.Bytes()); err != nil {
		return 0, err
	}
	hljs, err := fs.ReadFile(ui, "vendor/highlight/highlight.min.js")
	if err != nil {
		return 0, err
	}
	script := append(hljs, []byte("\n"+siteJS)...)
	if err := writeFile(out, "_zwiki/site.js", script); err != nil {
		return 0, err
	}

	// Images and other files the notes may use
	if err := w.Files(func(rel string) error {
		data, err := w.ReadFile(rel)
		if err != nil {
			return err
		}
		return writeFile(out, rel, data)
	}); err != nil {
		return 0, fmt.Errorf("copying files: %w", err)
	}

	tree := w.Tree()
	notes := w.NotePaths()
	for _, rel := range notes {
		page, ok := w.PageWith(rel, link)
		if !ok {
			continue
		}
		data, err := renderPage(w, tree, page, rel)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", rel, err)
		}
		if err := writeFile(out, htmlPath(rel), data); err != nil {
			return 0, err
		}
	}

	// index.html: the home note, a root README or index, else the first note
	if home := homeNote(w, notes); home != "" && htmlPath(home) != "index.html" {
		target := htmlPath(home)
		index := fmt.Sprintf(`<!DOCTYPE html><meta charset="utf-8"><meta http-equiv="refresh" content="0; url=%s"><title>%s</title><a href="%s">%s</a>`,
			html.EscapeString(escapeURL(target)), html.EscapeString(title(w)), html.EscapeString(escapeURL(target)), html.EscapeString(target))
		if err := writeFile(out, "index.html", []byte(index)); err != nil {
			return 0, err
		}
	}
	return len(notes), nil
}

func prepareOut(out string) error {
	entries, err := os.ReadDir(out)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(out, 0o755)
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("%s is not empty; choose an empty or new folder", out)
	}
	return nil
}

func writeFile(out, rel string, data []byte) error {
	p := filepath.Join(out, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

func title(w *wiki.Wiki) string {
	if w.Config.Title != "" {
		return w.Config.Title
	}
	return filepath.Base(w.Dir())
}

func homeNote(w *wiki.Wiki, notes []string) string {
	has := func(p string) bool {
		for _, n := range notes {
			if n == p {
				return true
			}
		}
		return false
	}
	for _, c := range []string{w.Config.Home, "README.md", "readme.md", "index.md"} {
		if c != "" && has(c) {
			return c
		}
	}
	if len(notes) > 0 {
		return notes[0]
	}
	return ""
}

// htmlPath: "adr/adr.md" -> "adr/adr.html"
func htmlPath(rel string) string {
	return strings.TrimSuffix(rel, path.Ext(rel)) + ".html"
}

// relativeTo makes target (wiki-relative) relative to the page at from.
func relativeTo(target, from string) string {
	fromDir := path.Dir(from)
	if fromDir == "." {
		return target
	}
	up := strings.Repeat("../", strings.Count(fromDir, "/")+1)
	return up + target
}

func escapeURL(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = strings.ReplaceAll(template.URLQueryEscaper(s), "+", "%20")
	}
	return strings.Join(parts, "/")
}

// link is the export's LinkFunc: notes link to their .html page, relatively.
func link(notePath, fragment, from string) string {
	href := escapeURL(relativeTo(htmlPath(notePath), from))
	if fragment != "" {
		href += "#" + template.URLQueryEscaper(fragment)
	}
	return href
}

var (
	rootRelative = regexp.MustCompile(`(\s(?:src|href))="/([^/"][^"]*)"`)
	mermaidBlock = regexp.MustCompile(`(?s)<pre><code class="language-mermaid">(.*?)</code></pre>`)
)

// rewriteHTML makes root-relative URLs relative to the page, and turns
// Mermaid blocks into inline SVG images (there's no server to draw them).
func rewriteHTML(body, from string) string {
	prefix := relativeTo("", from)
	body = rootRelative.ReplaceAllString(body, `$1="`+prefix+`$2"`)
	return mermaidBlock.ReplaceAllStringFunc(body, func(block string) string {
		source := html.UnescapeString(mermaidBlock.FindStringSubmatch(block)[1])
		svg, err := render.Diagram(source, false)
		if err != nil {
			return block + `<p class="diagram-error">Diagram could not be rendered: ` + html.EscapeString(err.Error()) + `</p>`
		}
		return `<figure class="diagram"><img alt="diagram" src="data:image/svg+xml;base64,` +
			base64.StdEncoding.EncodeToString(svg) + `"></figure>`
	})
}

type pageData struct {
	SiteTitle string
	Title     string
	Root      string
	Tags      []string
	Content   template.HTML
	Nav       template.HTML
	Backlinks []navLink
	Headings  []navLink
}

type navLink struct {
	Href, Text string
	Level      int
}

func renderPage(w *wiki.Wiki, tree *catalog.Folder, page wiki.Page, rel string) ([]byte, error) {
	data := pageData{
		SiteTitle: title(w),
		Title:     page.Title,
		Root:      relativeTo("", rel),
		Tags:      page.Tags,
		// The renderer's output is sanitised
		Content: template.HTML(rewriteHTML(page.HTML, rel)),
		Nav:     template.HTML(navHTML(tree, rel)),
	}
	for _, b := range page.Backlinks {
		data.Backlinks = append(data.Backlinks, navLink{Href: link(strings.TrimPrefix(b.Path, "/"), "", rel), Text: b.Title})
	}
	for _, h := range page.Headings {
		data.Headings = append(data.Headings, navLink{Href: "#" + h.ID, Text: h.Text, Level: h.Level})
	}
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// navHTML is the sidebar: folders as <details>, open on the way to the
// current page.
func navHTML(f *catalog.Folder, current string) string {
	var b strings.Builder
	b.WriteString("<ul>")
	for _, sub := range f.Folders {
		dir := strings.TrimPrefix(sub.Path, "/")
		open := ""
		if strings.HasPrefix(current, dir+"/") {
			open = " open"
		}
		fmt.Fprintf(&b, `<li><details%s><summary>%s</summary>%s</details></li>`, open, html.EscapeString(sub.Name), navHTML(sub, current))
	}
	for _, n := range f.Notes {
		rel := strings.TrimPrefix(n.Path, "/")
		cls := ""
		if rel == current {
			cls = ` class="active" aria-current="page"`
		}
		fmt.Fprintf(&b, `<li><a href="%s"%s title="%s">%s</a></li>`,
			html.EscapeString(link(rel, "", current)), cls, html.EscapeString(n.Title), html.EscapeString(n.Label))
	}
	b.WriteString("</ul>")
	return b.String()
}

const siteJS = `document.documentElement.classList.toggle("dark", matchMedia("(prefers-color-scheme: dark)").matches);
document.querySelectorAll("pre code:not(.language-mermaid)").forEach(function (c) { hljs.highlightElement(c); });
`
