package catalog

import (
	"path"
	"sort"
	"strings"
)

// Folder is the sidebar tree. Paths here have a leading slash, as in the API.
type Folder struct {
	Name    string     `json:"name"`
	Path    string     `json:"path"`
	Folders []*Folder  `json:"folders"`
	Notes   []TreeNote `json:"notes"`
}

type TreeNote struct {
	Path  string   `json:"path"`
	Title string   `json:"title"`
	Label string   `json:"label"`
	Tags  []string `json:"tags,omitempty"`
}

// Tree returns the folder tree, sorted naturally ("2" before "10"):
// folders by name, notes by their sidebar label.
func (c *Catalog) Tree() *Folder {
	c.mu.RLock()
	defer c.mu.RUnlock()

	root := &Folder{Name: "", Path: "/", Folders: []*Folder{}, Notes: []TreeNote{}}
	index := map[string]*Folder{".": root}

	var folder func(dir string) *Folder
	folder = func(dir string) *Folder {
		if f, ok := index[dir]; ok {
			return f
		}
		parent := folder(path.Dir(dir))
		f := &Folder{Name: path.Base(dir), Path: "/" + dir, Folders: []*Folder{}, Notes: []TreeNote{}}
		parent.Folders = append(parent.Folders, f)
		index[dir] = f
		return f
	}

	for d := range c.dirs {
		folder(d)
	}
	for _, e := range c.notes {
		f := folder(path.Dir(e.Path))
		f.Notes = append(f.Notes, TreeNote{Path: "/" + e.Path, Title: e.Title, Label: e.Label, Tags: e.Tags})
	}
	sortFolder(root)
	return root
}

func sortFolder(f *Folder) {
	sort.Slice(f.Notes, func(i, j int) bool {
		if f.Notes[i].Label != f.Notes[j].Label {
			return naturalLess(f.Notes[i].Label, f.Notes[j].Label)
		}
		return f.Notes[i].Path < f.Notes[j].Path
	})
	sort.Slice(f.Folders, func(i, j int) bool {
		return naturalLess(f.Folders[i].Name, f.Folders[j].Name)
	})
	for _, sub := range f.Folders {
		sortFolder(sub)
	}
}

// naturalLess compares case-insensitively, with runs of digits compared as
// numbers: "ADR 2" < "ADR 10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for len(a) > 0 && len(b) > 0 {
		aDigit, bDigit := isDigit(a[0]), isDigit(b[0])
		switch {
		case aDigit && bDigit:
			an, ar := leadingNumber(a)
			bn, br := leadingNumber(b)
			if an != bn {
				// Compare by length first so huge numbers don't overflow
				if len(an) != len(bn) {
					return len(an) < len(bn)
				}
				return an < bn
			}
			a, b = ar, br
		case aDigit != bDigit:
			return aDigit
		default:
			if a[0] != b[0] {
				return a[0] < b[0]
			}
			a, b = a[1:], b[1:]
		}
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// leadingNumber splits off leading digits, without leading zeros.
func leadingNumber(s string) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	n := strings.TrimLeft(s[:i], "0")
	return n, s[i:]
}
