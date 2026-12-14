// Package catalog keeps every note of a wiki in memory: titles, tags, the
// folder tree and the links between notes. It is the single source of truth
// for listings; Sync brings it up to date with the disk by re-reading only
// files whose size or modification time changed.
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emmanuelay/zwiki/internal/note"
	"github.com/emmanuelay/zwiki/internal/render"
	"github.com/emmanuelay/zwiki/internal/vault"
)

// Entry is one note. Paths are wiki-relative ("adr/adr.md").
type Entry struct {
	Path  string
	Title string
	// Label is the sidebar name: frontmatter title, else the file name.
	// Unlike Title it ignores the first heading, so the tree stays compact.
	Label   string
	Meta    map[string]string
	Tags    []string
	Body    string
	Links   []render.RawLink
	ModTime time.Time
	Size    int64
	// Version identifies the file's exact content; saves must name the
	// version they were based on, so edits made on disk aren't overwritten.
	Version string
	// ParseError is set when the frontmatter couldn't be read.
	ParseError string
}

// Changes reports what a Sync found.
type Changes struct {
	Added, Updated, Removed []string
	// Folders were added or removed.
	Folders bool
}

func (c Changes) Empty() bool {
	return len(c.Added)+len(c.Updated)+len(c.Removed) == 0 && !c.Folders
}

// Notes lists every note that was added, updated or removed.
func (c Changes) Notes() []string {
	all := append(append(append([]string{}, c.Added...), c.Updated...), c.Removed...)
	sort.Strings(all)
	return all
}

type Catalog struct {
	vault    *vault.Vault
	renderer *render.Renderer

	mu    sync.RWMutex
	notes map[string]*Entry
	dirs  map[string]bool

	// Lookup tables for link resolution, rebuilt lazily after changes
	lookupOnce *sync.Once
	byLower    map[string]string // lower-case path -> path
	byTitle    map[string]string // lower-case title -> path
	byName     map[string]string // lower-case file name without .md -> path
}

func New(v *vault.Vault, r *render.Renderer) *Catalog {
	return &Catalog{
		vault:      v,
		renderer:   r,
		notes:      map[string]*Entry{},
		dirs:       map[string]bool{},
		lookupOnce: &sync.Once{},
	}
}

// Sync walks the wiki and updates the catalog to match it.
func (c *Catalog) Sync() (Changes, error) {
	type found struct {
		size    int64
		modTime time.Time
	}
	files := map[string]found{}
	dirs := map[string]bool{}

	err := c.vault.Walk(func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			dirs[rel] = true
			return nil
		}
		if !strings.EqualFold(path.Ext(rel), ".md") || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files[rel] = found{size: info.Size(), modTime: info.ModTime()}
		return nil
	})
	if err != nil {
		return Changes{}, err
	}

	// Parse changed files outside the lock
	c.mu.RLock()
	var toRead []string
	for rel, f := range files {
		if e, ok := c.notes[rel]; !ok || e.Size != f.size || !e.ModTime.Equal(f.modTime) {
			toRead = append(toRead, rel)
		}
	}
	c.mu.RUnlock()

	parsed := map[string]*Entry{}
	for _, rel := range toRead {
		if e, err := c.read(rel); err == nil {
			parsed[rel] = e
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	var ch Changes
	for rel, e := range parsed {
		old, existed := c.notes[rel]
		switch {
		case !existed:
			ch.Added = append(ch.Added, rel)
		case old.Version != e.Version:
			ch.Updated = append(ch.Updated, rel)
		}
		c.notes[rel] = e
	}
	for rel := range c.notes {
		if _, ok := files[rel]; !ok {
			delete(c.notes, rel)
			ch.Removed = append(ch.Removed, rel)
		}
	}
	if len(dirs) != len(c.dirs) {
		ch.Folders = true
	} else {
		for d := range dirs {
			if !c.dirs[d] {
				ch.Folders = true
				break
			}
		}
	}
	c.dirs = dirs
	sort.Strings(ch.Added)
	sort.Strings(ch.Updated)
	sort.Strings(ch.Removed)
	if !ch.Empty() {
		c.lookupOnce = &sync.Once{}
	}
	return ch, nil
}

// Refresh re-reads one note right away (after zwiki itself wrote it), so the
// next request sees the change without waiting for the file watcher.
// It returns the entry, or false if the file is gone.
func (c *Catalog) Refresh(rel string) (Entry, bool) {
	e, err := c.read(rel)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lookupOnce = &sync.Once{}
	if err != nil {
		delete(c.notes, rel)
		return Entry{}, false
	}
	c.notes[rel] = e
	for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
		c.dirs[d] = true
	}
	return *e, true
}

func (c *Catalog) read(rel string) (*Entry, error) {
	info, err := c.vault.Stat(rel)
	if err != nil {
		return nil, err
	}
	data, err := c.vault.ReadFile(rel)
	if err != nil {
		return nil, err
	}
	n, perr := note.Parse(data, rel)
	e := &Entry{
		Path:    rel,
		Title:   n.Title,
		Label:   label(n.Meta, rel),
		Meta:    n.Meta,
		Tags:    n.Tags,
		Body:    n.Body,
		Links:   c.renderer.Links([]byte(n.Body)),
		ModTime: info.ModTime(),
		Size:    info.Size(),
		Version: VersionOf(data),
	}
	if perr != nil {
		e.ParseError = perr.Error()
	}
	return e, nil
}

// VersionOf identifies a file's content (see Entry.Version).
func VersionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12])
}

func label(meta map[string]string, rel string) string {
	if t := strings.TrimSpace(meta["title"]); t != "" {
		return t
	}
	return strings.TrimSuffix(path.Base(rel), path.Ext(rel))
}

// Get returns a note.
func (c *Catalog) Get(rel string) (Entry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.notes[rel]
	if !ok {
		return Entry{}, false
	}
	return *e, true
}

// Notes returns all notes ordered by path.
func (c *Catalog) Notes() []Entry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Entry, 0, len(c.notes))
	for _, e := range c.notes {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// IsFolder reports whether rel is a known folder.
func (c *Catalog) IsFolder(rel string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.dirs[rel]
}

// TagCount is a tag and how many notes carry it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Tags lists all tags, most used first.
func (c *Catalog) Tags() []TagCount {
	c.mu.RLock()
	counts := map[string]int{}
	for _, e := range c.notes {
		for _, t := range e.Tags {
			counts[t]++
		}
	}
	c.mu.RUnlock()

	out := make([]TagCount, 0, len(counts))
	for t, n := range counts {
		out = append(out, TagCount{Tag: t, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return strings.ToLower(out[i].Tag) < strings.ToLower(out[j].Tag)
	})
	return out
}
