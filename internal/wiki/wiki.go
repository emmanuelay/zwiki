// Package wiki is zwiki's application layer: it ties the vault (files), the
// catalog (what's in them), search and rendering together, and tells
// subscribers when something changed. The HTTP server and the exporter only
// talk to this package.
package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/emmanuelay/zwiki/internal/catalog"
	"github.com/emmanuelay/zwiki/internal/config"
	"github.com/emmanuelay/zwiki/internal/note"
	"github.com/emmanuelay/zwiki/internal/render"
	"github.com/emmanuelay/zwiki/internal/search"
	"github.com/emmanuelay/zwiki/internal/vault"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
	// ErrConflict: the note changed on disk since the editor loaded it.
	ErrConflict = errors.New("the note was changed since it was opened")
	ErrReadOnly = errors.New("this wiki is read-only")
	ErrInvalid  = errors.New("invalid path")
)

type Wiki struct {
	Config   config.Config
	vault    *vault.Vault
	catalog  *catalog.Catalog
	search   *search.Index
	renderer *render.Renderer
	events   *Hub
	now      func() time.Time
}

// Open loads the wiki in dir: its config, every note, and the search index.
func Open(dir string, cfg config.Config) (*Wiki, error) {
	v, err := vault.Open(dir, cfg.IgnoreRules(dir))
	if err != nil {
		return nil, err
	}
	r := render.New()
	idx, err := search.New()
	if err != nil {
		v.Close()
		return nil, err
	}
	w := &Wiki{
		Config:   cfg,
		vault:    v,
		catalog:  catalog.New(v, r),
		search:   idx,
		renderer: r,
		events:   NewHub(),
		now:      time.Now,
	}
	if _, err := w.catalog.Sync(); err != nil {
		v.Close()
		return nil, fmt.Errorf("failed reading the wiki: %w", err)
	}
	docs := []search.Document{}
	for _, e := range w.catalog.Notes() {
		docs = append(docs, document(e))
	}
	if err := idx.Batch(docs); err != nil {
		v.Close()
		return nil, fmt.Errorf("failed building the search index: %w", err)
	}
	return w, nil
}

func (w *Wiki) Close() error { return w.vault.Close() }

// Dir is the wiki folder (for the file watcher and messages).
func (w *Wiki) Dir() string { return w.vault.Dir() }

// FS is the wiki folder, read-only, for serving images and other files.
func (w *Wiki) FS() fs.FS { return w.vault.FS() }

// Ignored reports whether a wiki-relative path is hidden.
func (w *Wiki) Ignored(rel string, isDir bool) bool { return w.vault.Ignored(rel, isDir) }

func (w *Wiki) Subscribe() chan Event    { return w.events.Subscribe() }
func (w *Wiki) Unsubscribe(c chan Event) { w.events.Unsubscribe(c) }

func document(e catalog.Entry) search.Document {
	return search.Document{Path: "/" + e.Path, Title: e.Title, Content: e.Body, Tags: e.Tags}
}

// Sync brings the catalog and search index up to date with the disk and
// tells subscribers which notes changed. The file watcher calls it.
func (w *Wiki) Sync() (catalog.Changes, error) {
	ch, err := w.catalog.Sync()
	if err != nil || ch.Empty() {
		return ch, err
	}
	for _, rel := range append(append([]string{}, ch.Added...), ch.Updated...) {
		if e, ok := w.catalog.Get(rel); ok {
			w.search.Upsert(document(e))
		}
	}
	for _, rel := range ch.Removed {
		w.search.Delete("/" + rel)
	}
	w.events.Broadcast(Event{Type: EventTreeChanged, Paths: apiPaths(ch.Notes())})
	return ch, nil
}

// AssetsChanged tells subscribers that non-note files changed.
func (w *Wiki) AssetsChanged(paths []string) {
	if len(paths) > 0 {
		w.events.Broadcast(Event{Type: EventAssetsChanged, Paths: apiPaths(paths)})
	}
}

// afterWrite updates the catalog and search for notes zwiki itself changed,
// right away rather than when the watcher notices, and notifies subscribers.
func (w *Wiki) afterWrite(changed ...string) {
	for _, rel := range changed {
		if e, ok := w.catalog.Refresh(rel); ok {
			w.search.Upsert(document(e))
		} else {
			w.search.Delete("/" + rel)
		}
	}
	w.events.Broadcast(Event{Type: EventTreeChanged, Paths: apiPaths(changed)})
}

func apiPaths(rels []string) []string {
	out := make([]string, len(rels))
	for i, r := range rels {
		out[i] = "/" + r
	}
	return out
}

// --- Reading ---

// Tree is the folder tree for the sidebar.
func (w *Wiki) Tree() *catalog.Folder { return w.catalog.Tree() }

// Tags lists all tags with counts.
func (w *Wiki) Tags() []catalog.TagCount { return w.catalog.Tags() }

// BrokenLinks lists links to notes that don't exist.
func (w *Wiki) BrokenLinks() []catalog.BrokenLink { return w.catalog.BrokenLinks() }

// Search runs a full-text search.
func (w *Wiki) Search(q string, limit int) ([]search.Result, []search.FacetEntry, error) {
	return w.search.Search(q, limit)
}

// Page is a note ready to show.
type Page struct {
	Path       string            `json:"path"`
	Title      string            `json:"title"`
	Meta       map[string]string `json:"meta"`
	Tags       []string          `json:"tags"`
	Content    string            `json:"content"`
	HTML       string            `json:"html"`
	Headings   []render.Heading  `json:"headings"`
	Backlinks  []catalog.NoteRef `json:"backlinks"`
	Version    string            `json:"version"`
	ModTime    time.Time         `json:"modTime"`
	ParseError string            `json:"parseError,omitempty"`
}

// Page renders the note at p (an API path such as "/adr/adr.md").
func (w *Wiki) Page(p string) (Page, error) {
	rel, err := w.notePath(p)
	if err != nil {
		return Page{}, err
	}
	e, ok := w.catalog.Get(rel)
	if !ok {
		// Not seen by the catalog yet (just created on disk): try reading it now
		if e, ok = w.catalog.Refresh(rel); !ok {
			return Page{}, ErrNotFound
		}
	}
	return w.page(e, render.WebLink), nil
}

func (w *Wiki) page(e catalog.Entry, link render.LinkFunc) Page {
	res := w.renderer.Render([]byte(e.Body), e.Path, w.catalog, link)
	tags := e.Tags
	if tags == nil {
		tags = []string{}
	}
	meta := e.Meta
	if meta == nil {
		meta = map[string]string{}
	}
	return Page{
		Path:       "/" + e.Path,
		Title:      e.Title,
		Meta:       meta,
		Tags:       tags,
		Content:    e.Body,
		HTML:       res.HTML,
		Headings:   res.Headings,
		Backlinks:  w.catalog.Backlinks(e.Path),
		Version:    e.Version,
		ModTime:    e.ModTime,
		ParseError: e.ParseError,
	}
}

// Templates lists the notes in the configured templates folder.
func (w *Wiki) Templates() []catalog.NoteRef {
	refs := []catalog.NoteRef{}
	if w.Config.Templates == "" {
		return refs
	}
	prefix := w.Config.Templates + "/"
	for _, e := range w.catalog.Notes() {
		if strings.HasPrefix(e.Path, prefix) {
			refs = append(refs, catalog.NoteRef{Path: "/" + e.Path, Title: e.Title})
		}
	}
	return refs
}

// --- Writing ---

// Save writes an edited note. baseVersion is the version the editor loaded;
// if the file has changed since, nothing is written and ErrConflict returned.
// An empty baseVersion skips the check.
func (w *Wiki) Save(p, content string, meta map[string]string, baseVersion string) (Page, error) {
	if w.Config.ReadOnly {
		return Page{}, ErrReadOnly
	}
	rel, err := w.notePath(p)
	if err != nil {
		return Page{}, err
	}
	original, err := w.vault.ReadFile(rel)
	if err != nil {
		return Page{}, mapErr(err)
	}
	// Compare against the file as it is now, not the catalog's copy, which
	// may lag behind an edit made a moment ago.
	if baseVersion != "" && catalog.VersionOf(original) != baseVersion {
		return Page{}, ErrConflict
	}
	out, err := note.Update(original, meta, content)
	if err != nil {
		return Page{}, err
	}
	if err := w.vault.WriteFile(rel, out); err != nil {
		return Page{}, mapErr(err)
	}
	w.afterWrite(rel)
	e, _ := w.catalog.Get(rel)
	return w.page(e, render.WebLink), nil
}

// Create makes a new note at p, from a template note if one is given.
func (w *Wiki) Create(p, template string) (string, error) {
	if w.Config.ReadOnly {
		return "", ErrReadOnly
	}
	if !strings.EqualFold(path.Ext(p), ".md") {
		p += ".md"
	}
	rel, err := w.notePath(p)
	if err != nil {
		return "", err
	}
	name := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	content := note.New(name)
	if template != "" {
		tplRel, err := w.notePath(template)
		if err != nil {
			return "", err
		}
		tpl, err := w.vault.ReadFile(tplRel)
		if err != nil {
			return "", fmt.Errorf("template: %w", mapErr(err))
		}
		content = note.FromTemplate(tpl, name, w.now())
	}
	if err := w.vault.CreateFile(rel, content); err != nil {
		return "", mapErr(err)
	}
	w.afterWrite(rel)
	return "/" + rel, nil
}

// Delete removes a note.
func (w *Wiki) Delete(p string) error {
	if w.Config.ReadOnly {
		return ErrReadOnly
	}
	rel, err := w.notePath(p)
	if err != nil {
		return err
	}
	if err := w.vault.Remove(rel); err != nil {
		return mapErr(err)
	}
	w.afterWrite(rel)
	return nil
}

// Moved is the result of a move.
type Moved struct {
	// Path is where the note or folder is now.
	Path string `json:"path"`
	// Updated lists the notes whose links were rewritten to follow the move.
	Updated []string `json:"updated"`
}

// Move renames or moves a note or a folder; it never overwrites. Relative
// links the move would break, to the moved files and from moved notes, are
// rewritten to match.
func (w *Wiki) Move(from, to string) (Moved, error) {
	if w.Config.ReadOnly {
		return Moved{}, ErrReadOnly
	}
	src, err := w.vault.Clean(from)
	if err != nil {
		return Moved{}, ErrInvalid
	}
	isNote := !w.catalog.IsFolder(src)
	if isNote && !strings.EqualFold(path.Ext(to), ".md") {
		to += ".md"
	}
	dst, err := w.vault.Clean(to)
	if err != nil {
		return Moved{}, ErrInvalid
	}
	before := w.notePathsNow()
	if err := w.vault.Move(src, dst); err != nil {
		return Moved{}, mapErr(err)
	}
	updated := w.relink(src, dst, before)
	if isNote {
		w.afterWrite(append([]string{src, dst}, updated...)...)
	} else {
		w.Sync()
	}
	return Moved{Path: "/" + dst, Updated: apiPaths(updated)}, nil
}

// notePathsNow lists every note in the catalog.
func (w *Wiki) notePathsNow() []string {
	notes := w.catalog.Notes()
	out := make([]string, len(notes))
	for i, e := range notes {
		out[i] = e.Path
	}
	return out
}

// CreateFolder makes a folder (and any missing parents).
func (w *Wiki) CreateFolder(p string) (string, error) {
	if w.Config.ReadOnly {
		return "", ErrReadOnly
	}
	rel, err := w.vault.Clean(p)
	if err != nil {
		return "", ErrInvalid
	}
	if err := w.vault.Mkdir(rel); err != nil {
		return "", mapErr(err)
	}
	w.Sync()
	return "/" + rel, nil
}

// DeleteFolder removes a folder and everything in it.
func (w *Wiki) DeleteFolder(p string) error {
	if w.Config.ReadOnly {
		return ErrReadOnly
	}
	rel, err := w.vault.Clean(p)
	if err != nil {
		return ErrInvalid
	}
	if err := w.vault.RemoveAll(rel); err != nil {
		return mapErr(err)
	}
	w.Sync()
	return nil
}

func (w *Wiki) notePath(p string) (string, error) {
	rel, err := w.vault.CleanNote(p)
	switch {
	case errors.Is(err, vault.ErrNotNote):
		return "", fmt.Errorf("%w: not a markdown note", ErrInvalid)
	case err != nil:
		return "", ErrInvalid
	}
	return rel, nil
}

// mapErr turns filesystem errors into the wiki's, without leaking absolute paths.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return ErrNotFound
	case errors.Is(err, fs.ErrExist):
		return ErrExists
	case errors.Is(err, vault.ErrInvalidPath), errors.Is(err, vault.ErrNotNote):
		return ErrInvalid
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s failed: %v", pe.Op, pe.Err)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return fmt.Errorf("%s failed: %v", le.Op, le.Err)
	}
	return err
}

// --- Export support ---

// NotePaths lists every note, wiki-relative, in path order.
func (w *Wiki) NotePaths() []string {
	notes := w.catalog.Notes()
	out := make([]string, len(notes))
	for i, e := range notes {
		out[i] = e.Path
	}
	return out
}

// PageWith renders a note with a custom link builder (for static export).
func (w *Wiki) PageWith(rel string, link render.LinkFunc) (Page, bool) {
	e, ok := w.catalog.Get(rel)
	if !ok {
		return Page{}, false
	}
	return w.page(e, link), true
}

// Files calls fn for every file in the wiki that isn't a note or hidden.
func (w *Wiki) Files(fn func(rel string) error) error {
	return w.vault.Walk(func(rel string, d fs.DirEntry) error {
		if d.IsDir() || !d.Type().IsRegular() || strings.EqualFold(path.Ext(rel), ".md") {
			return nil
		}
		return fn(rel)
	})
}

// ReadFile reads a file from the wiki.
func (w *Wiki) ReadFile(rel string) ([]byte, error) { return w.vault.ReadFile(rel) }
