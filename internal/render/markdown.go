// Package render turns notes into HTML on the server: one rendering path for
// the web UI and for static export. Links between notes are resolved here,
// headings get stable ids, and the result is sanitised so a note can't run
// scripts in the browser.
package render

import (
	"bytes"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.abhg.dev/goldmark/wikilink"
)

// Resolver finds notes for links. Paths are wiki-relative ("adr/adr.md").
type Resolver interface {
	// ResolvePath resolves a markdown link target such as "../x.md" or
	// "/adr/adr.md" written in the note at from.
	ResolvePath(target, from string) (string, bool)
	// ResolveName resolves a [[wiki-link]] by title, file name or path.
	ResolveName(name string) (string, bool)
}

// LinkFunc builds the href for a link to a note, with an optional #fragment.
type LinkFunc func(notePath, fragment, from string) string

// WebLink is the href used by the web UI: the note's root-relative path.
func WebLink(notePath, fragment, _ string) string {
	href := "/" + escapePath(notePath)
	if fragment != "" {
		href += "#" + url.PathEscape(fragment)
	}
	return href
}

// Heading is an entry of a note's outline.
type Heading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
	ID    string `json:"id"`
}

// Link is a link from a note to another note.
type Link struct {
	// Target is the resolved wiki-relative path, or "" when broken.
	Target string `json:"target,omitempty"`
	// Raw is what the note wrote: "../x.md" or the wiki-link name.
	Raw string `json:"raw"`
}

// RawLink is an unresolved link as written in a note.
type RawLink struct {
	Wiki   bool   // [[name]] rather than [text](path.md)
	Target string // the name, or the path without #fragment
}

type Result struct {
	HTML     string    `json:"html"`
	Headings []Heading `json:"headings"`
	Links    []Link    `json:"links"`
}

type Renderer struct {
	md     goldmark.Markdown
	policy *bluemonday.Policy
}

func New() *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote),
		goldmark.WithParserOptions(
			parser.WithInlineParsers(util.Prioritized(&wikilink.Parser{}, 199)),
		),
		goldmark.WithRendererOptions(
			// Raw HTML in notes is allowed here and cleaned by the sanitiser
			html.WithUnsafe(),
			// Single newlines become <br>, as in the previous client-side renderer
			html.WithHardWraps(),
		),
	)
	return &Renderer{md: md, policy: newPolicy()}
}

func newPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowStyling() // class and id
	p.AllowElements("details", "summary", "kbd", "mark", "figure", "figcaption", "section")
	p.AllowAttrs("open").OnElements("details")
	p.AllowAttrs("data-path", "data-anchor", "data-missing").OnElements("a")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowAttrs("align").OnElements("td", "th")
	p.AllowDataURIImages()
	p.RequireNoFollowOnLinks(false)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}

// Render renders the markdown body of the note at from.
func (r *Renderer) Render(body []byte, from string, res Resolver, link LinkFunc) Result {
	if link == nil {
		link = WebLink
	}
	doc := r.md.Parser().Parse(text.NewReader(body))
	out := Result{Headings: []Heading{}, Links: []Link{}}

	seenIDs := map[string]int{}
	var replace []func()

	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Heading:
			txt := plainText(node, body)
			id := slugify(txt)
			if c := seenIDs[id]; c > 0 {
				seenIDs[id] = c + 1
				id = id + "-" + strconv.Itoa(c)
			} else {
				seenIDs[id] = 1
			}
			node.SetAttributeString("id", []byte(id))
			out.Headings = append(out.Headings, Heading{Level: node.Level, Text: txt, ID: id})

		case *wikilink.Node:
			replace = append(replace, r.wikiLink(node, from, res, link, &out))
			return ast.WalkSkipChildren, nil

		case *ast.Link:
			r.docLink(node, from, res, link, &out)

		case *ast.Image:
			node.Destination = []byte(assetURL(string(node.Destination), from))
		}
		return ast.WalkContinue, nil
	})
	for _, f := range replace {
		f()
	}

	var buf bytes.Buffer
	if err := r.md.Renderer().Render(&buf, body, doc); err != nil {
		buf.Reset()
		buf.WriteString("<pre>")
		buf.WriteString(htmlEscape(string(body)))
		buf.WriteString("</pre>")
	}
	out.HTML = r.policy.Sanitize(buf.String())
	return out
}

// Links lists the links a note makes, unresolved. Used to index backlinks
// without rendering HTML.
func (r *Renderer) Links(body []byte) []RawLink {
	doc := r.md.Parser().Parse(text.NewReader(body))
	var links []RawLink
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *wikilink.Node:
			if !node.Embed && len(node.Target) > 0 {
				links = append(links, RawLink{Wiki: true, Target: string(node.Target)})
			}
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			if target, _, ok := docTarget(string(node.Destination)); ok {
				links = append(links, RawLink{Target: target})
			}
		}
		return ast.WalkContinue, nil
	})
	return links
}

// wikiLink replaces a [[wiki-link]] with a regular link (or an image for
// ![[embed.png]]). The replacement runs after the walk.
func (r *Renderer) wikiLink(node *wikilink.Node, from string, res Resolver, link LinkFunc, out *Result) func() {
	target := string(node.Target)
	fragment := string(node.Fragment)

	if node.Embed {
		img := ast.NewImage(ast.NewLink())
		img.Destination = []byte(assetURL(target, from))
		img.AppendChild(img, ast.NewString([]byte(path.Base(target))))
		return func() { node.Parent().ReplaceChild(node.Parent(), node, img) }
	}

	a := ast.NewLink()
	// Keep the label (children) of the wiki-link
	for c := node.FirstChild(); c != nil; {
		next := c.NextSibling()
		a.AppendChild(a, c)
		c = next
	}
	if a.FirstChild() == nil {
		a.AppendChild(a, ast.NewString([]byte(string(node.Target))))
	}

	switch {
	case target == "" && fragment != "":
		// [[#Heading]] within the same note
		id := slugify(fragment)
		a.Destination = []byte("#" + id)
		a.SetAttributeString("data-anchor", []byte(id))
	default:
		p, ok := res.ResolveName(target)
		if ok {
			id := ""
			if fragment != "" {
				id = slugify(fragment)
			}
			a.Destination = []byte(link(p, id, from))
			a.SetAttributeString("class", []byte("wiki-link"))
			a.SetAttributeString("data-path", []byte("/"+p))
			if id != "" {
				a.SetAttributeString("data-anchor", []byte(id))
			}
			out.Links = append(out.Links, Link{Target: p, Raw: target})
		} else {
			a.Destination = []byte("#")
			a.SetAttributeString("class", []byte("wiki-link broken-link"))
			a.SetAttributeString("data-missing", []byte(target))
			a.SetAttributeString("title", []byte("No note called “"+target+"”"))
			out.Links = append(out.Links, Link{Raw: target})
		}
	}
	return func() { node.Parent().ReplaceChild(node.Parent(), node, a) }
}

// docLink points [text](other.md#part) links at the resolved note.
func (r *Renderer) docLink(node *ast.Link, from string, res Resolver, link LinkFunc, out *Result) {
	dest := string(node.Destination)
	if strings.HasPrefix(dest, "#") && len(dest) > 1 {
		node.SetAttributeString("data-anchor", []byte(decode(dest[1:])))
		return
	}
	target, fragment, ok := docTarget(dest)
	if !ok {
		return
	}
	p, found := res.ResolvePath(target, from)
	if !found {
		node.SetAttributeString("class", []byte("broken-link"))
		node.SetAttributeString("data-missing", []byte(target))
		out.Links = append(out.Links, Link{Raw: target})
		return
	}
	node.Destination = []byte(link(p, fragment, from))
	node.SetAttributeString("data-path", []byte("/"+p))
	if fragment != "" {
		node.SetAttributeString("data-anchor", []byte(fragment))
	}
	out.Links = append(out.Links, Link{Target: p, Raw: target})
}

var scheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// docTarget splits a link destination to a note into path and fragment.
// Only scheme-less links ending in .md count.
func docTarget(dest string) (target, fragment string, ok bool) {
	if dest == "" || scheme.MatchString(dest) || strings.HasPrefix(dest, "//") {
		return "", "", false
	}
	target, fragment, _ = strings.Cut(dest, "#")
	target, _, _ = strings.Cut(target, "?")
	target = decode(target)
	if !strings.EqualFold(path.Ext(target), ".md") {
		return "", "", false
	}
	return target, decode(fragment), true
}

// assetURL makes a relative image path root-relative to the note's folder,
// so "img/x.png" in "adr/adr.md" loads "/adr/img/x.png".
func assetURL(dest, from string) string {
	if dest == "" || scheme.MatchString(dest) || strings.HasPrefix(dest, "/") || strings.HasPrefix(dest, "#") {
		return dest
	}
	p, rest := dest, ""
	if i := strings.IndexAny(dest, "?#"); i >= 0 {
		p, rest = dest[:i], dest[i:]
	}
	joined := path.Join("/", path.Dir("/"+from), decode(p))
	return "/" + escapePath(strings.TrimPrefix(joined, "/")) + rest
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func decode(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

// slugify makes GitHub-style heading ids: "1. Syfte och omfattning" ->
// "1-syfte-och-omfattning". Letters in any script are kept.
func slugify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	return b.String()
}

// plainText collects the visible text of a node: code spans, link labels and
// emphasis all reduce to their text.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch t := c.(type) {
			case *ast.Text:
				b.Write(t.Segment.Value(src))
				if t.SoftLineBreak() || t.HardLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.String:
				b.Write(t.Value)
			case *wikilink.Node:
				if t.FirstChild() != nil {
					walk(t)
				} else {
					b.Write(t.Target)
				}
			default:
				walk(c)
			}
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
