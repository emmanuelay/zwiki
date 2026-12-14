// Package search is zwiki's full-text index (bleve, in memory). It's fed
// from the catalog: Upsert on add/change, Delete on removal.
package search

import (
	"fmt"
	"strings"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/analysis/analyzer/keyword"
	"github.com/blevesearch/bleve/v2/mapping"
	"github.com/blevesearch/bleve/v2/search/query"
)

// Document is what gets indexed for a note.
type Document struct {
	Path    string   `json:"path"`
	Title   string   `json:"title"`
	Content string   `json:"content"`
	Tags    []string `json:"tags"`
	// TagText makes tags searchable as words; Tags (kept as-is) feeds facets.
	TagText string `json:"tagtext"`
}

type Result struct {
	Path      string              `json:"path"`
	Title     string              `json:"title"`
	Score     float64             `json:"score"`
	Fragments map[string][]string `json:"fragments,omitempty"`
	Tags      []string            `json:"tags,omitempty"`
}

type FacetEntry struct {
	Term  string `json:"term"`
	Count int    `json:"count"`
}

type Index struct {
	index bleve.Index
}

func New() (*Index, error) {
	im := bleve.NewIndexMapping()
	doc := bleve.NewDocumentMapping()

	// The "standard" analyzer lower-cases and splits words without English
	// stemming, which suits a wiki that's partly Swedish.
	text := func() *mapping.FieldMapping {
		f := bleve.NewTextFieldMapping()
		f.Analyzer = "standard"
		f.Store = true
		f.IncludeTermVectors = true
		return f
	}
	doc.AddFieldMappingsAt("title", text())
	doc.AddFieldMappingsAt("content", text())
	tagText := text()
	tagText.Store = false
	doc.AddFieldMappingsAt("tagtext", tagText)

	path := bleve.NewTextFieldMapping()
	path.Store = true
	path.Index = false
	doc.AddFieldMappingsAt("path", path)

	tags := bleve.NewTextFieldMapping()
	tags.Analyzer = keyword.Name
	tags.Store = true
	doc.AddFieldMappingsAt("tags", tags)

	im.DefaultMapping = doc
	idx, err := bleve.NewMemOnly(im)
	if err != nil {
		return nil, fmt.Errorf("failed creating in-memory index: %w", err)
	}
	return &Index{index: idx}, nil
}

// Upsert adds or replaces a note. id is its API path ("/adr/adr.md").
func (si *Index) Upsert(d Document) error { return si.index.Index(d.Path, d.prepared()) }

func (d Document) prepared() Document {
	d.TagText = strings.Join(d.Tags, " ")
	return d
}

func (si *Index) Delete(path string) error { return si.index.Delete(path) }

// Batch replaces many notes at once (initial load).
func (si *Index) Batch(docs []Document) error {
	b := si.index.NewBatch()
	for _, d := range docs {
		if err := b.Index(d.Path, d.prepared()); err != nil {
			return err
		}
	}
	return si.index.Batch(b)
}

// Search finds notes containing every word of q. Each word matches whole
// words or word prefixes ("auth" finds "authorization"), and matches in the
// title rank above matches in the text.
func (si *Index) Search(q string, limit int) ([]Result, []FacetEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return []Result{}, nil, nil
	}

	var must []query.Query
	for _, w := range words {
		var anyOf []query.Query
		for _, field := range []struct {
			name  string
			boost float64
		}{{"title", 4}, {"content", 1}} {
			m := bleve.NewMatchQuery(w)
			m.SetField(field.name)
			m.SetBoost(field.boost * 2)
			p := bleve.NewPrefixQuery(w)
			p.SetField(field.name)
			p.SetBoost(field.boost)
			anyOf = append(anyOf, m, p)
		}
		tag := bleve.NewMatchQuery(w)
		tag.SetField("tagtext")
		tag.SetBoost(3)
		anyOf = append(anyOf, tag)
		must = append(must, bleve.NewDisjunctionQuery(anyOf...))
	}

	req := bleve.NewSearchRequestOptions(bleve.NewConjunctionQuery(must...), limit, 0, false)
	req.Highlight = bleve.NewHighlightWithStyle("html")
	req.Highlight.AddField("content")
	req.Highlight.AddField("title")
	req.Fields = []string{"title", "path", "tags"}
	req.AddFacet("tags", bleve.NewFacetRequest("tags", 50))

	res, err := si.index.Search(req)
	if err != nil {
		return nil, nil, fmt.Errorf("search failed: %w", err)
	}

	results := make([]Result, 0, len(res.Hits))
	for _, hit := range res.Hits {
		r := Result{Path: hit.ID, Score: hit.Score, Fragments: hit.Fragments}
		if title, ok := hit.Fields["title"].(string); ok {
			r.Title = title
		}
		switch v := hit.Fields["tags"].(type) {
		case string:
			r.Tags = []string{v}
		case []any:
			for _, t := range v {
				if s, ok := t.(string); ok {
					r.Tags = append(r.Tags, s)
				}
			}
		}
		results = append(results, r)
	}

	var facets []FacetEntry
	if f, ok := res.Facets["tags"]; ok && f.Terms != nil {
		for _, term := range f.Terms.Terms() {
			facets = append(facets, FacetEntry{Term: term.Term, Count: term.Count})
		}
	}
	return results, facets, nil
}
