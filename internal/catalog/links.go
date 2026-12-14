package catalog

import (
	"path"
	"sort"
	"strings"
)

func (c *Catalog) buildLookup() {
	c.byLower = make(map[string]string, len(c.notes))
	c.byTitle = make(map[string]string, len(c.notes))
	c.byName = make(map[string]string, len(c.notes))
	// Visit in path order so ambiguous names resolve the same way every time
	paths := make([]string, 0, len(c.notes))
	for p := range c.notes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		e := c.notes[p]
		setOnce(c.byLower, strings.ToLower(p), p)
		setOnce(c.byTitle, strings.ToLower(e.Title), p)
		setOnce(c.byName, strings.ToLower(strings.TrimSuffix(path.Base(p), path.Ext(p))), p)
	}
}

func setOnce(m map[string]string, k, v string) {
	if _, ok := m[k]; !ok {
		m[k] = v
	}
}

// lookup returns the lookup tables; callers hold at least the read lock.
func (c *Catalog) lookup() (byLower, byTitle, byName map[string]string) {
	once := c.lookupOnce
	once.Do(c.buildLookup)
	return c.byLower, c.byTitle, c.byName
}

// ResolvePath resolves a markdown link such as "../x.md" or "/adr/adr.md"
// written in the note at from. Matching falls back to case-insensitive.
func (c *Catalog) ResolvePath(target, from string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.resolvePath(target, from)
}

func (c *Catalog) resolvePath(target, from string) (string, bool) {
	var p string
	if strings.HasPrefix(target, "/") {
		p = path.Clean(target)
	} else {
		p = path.Join("/", path.Dir("/"+from), target)
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" || strings.HasPrefix(p, "../") {
		return "", false
	}
	if _, ok := c.notes[p]; ok {
		return p, true
	}
	byLower, _, _ := c.lookup()
	got, ok := byLower[strings.ToLower(p)]
	return got, ok
}

// ResolveName resolves a [[wiki-link]]: by path ("adr/adr" or "adr/adr.md"),
// then by title, then by file name. All case-insensitive.
func (c *Catalog) ResolveName(name string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.resolveName(name)
}

func (c *Catalog) resolveName(name string) (string, bool) {
	key := strings.ToLower(strings.Trim(strings.TrimSpace(name), "/"))
	if key == "" {
		return "", false
	}
	byLower, byTitle, byName := c.lookup()
	if p, ok := byLower[key]; ok {
		return p, true
	}
	if p, ok := byLower[key+".md"]; ok {
		return p, true
	}
	if p, ok := byTitle[key]; ok {
		return p, true
	}
	if p, ok := byName[strings.TrimSuffix(key, ".md")]; ok {
		return p, true
	}
	return "", false
}

// NoteRef points at a note.
type NoteRef struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// Backlinks lists the notes that link to rel.
func (c *Catalog) Backlinks(rel string) []NoteRef {
	c.mu.RLock()
	defer c.mu.RUnlock()
	refs := []NoteRef{}
	for _, e := range c.sorted() {
		if e.Path == rel {
			continue
		}
		for _, l := range e.Links {
			if target, ok := c.resolve(l.Wiki, l.Target, e.Path); ok && target == rel {
				refs = append(refs, NoteRef{Path: "/" + e.Path, Title: e.Title})
				break
			}
		}
	}
	return refs
}

// BrokenLink is a link to a note that doesn't exist.
type BrokenLink struct {
	From   NoteRef `json:"from"`
	Target string  `json:"target"`
}

// BrokenLinks lists every link that doesn't resolve, by note.
func (c *Catalog) BrokenLinks() []BrokenLink {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := []BrokenLink{}
	for _, e := range c.sorted() {
		for _, l := range e.Links {
			if _, ok := c.resolve(l.Wiki, l.Target, e.Path); !ok {
				out = append(out, BrokenLink{From: NoteRef{Path: "/" + e.Path, Title: e.Title}, Target: l.Target})
			}
		}
	}
	return out
}

func (c *Catalog) resolve(wiki bool, target, from string) (string, bool) {
	if wiki {
		return c.resolveName(target)
	}
	return c.resolvePath(target, from)
}

// sorted returns entries in path order; callers hold the read lock.
func (c *Catalog) sorted() []*Entry {
	out := make([]*Entry, 0, len(c.notes))
	for _, e := range c.notes {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

