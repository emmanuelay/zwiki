package search

import "testing"

func TestSearch(t *testing.T) {
	idx, err := New()
	if err != nil {
		t.Fatal(err)
	}
	err = idx.Batch([]Document{
		{Path: "/a.md", Title: "Auktorisering", Content: "Access Management Service prövar åtkomst.", Tags: []string{"Architecture"}},
		{Path: "/b.md", Title: "Driftsättning", Content: "Auktorisering nämns här i texten.", Tags: []string{"Service"}},
		{Path: "/c.md", Title: "Ordlista", Content: "Inget relevant."},
	})
	if err != nil {
		t.Fatal(err)
	}

	res, facets, err := idx.Search("auktor", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].Path != "/a.md" {
		t.Fatalf("prefix search = %+v (title match should rank first)", res)
	}
	if len(facets) != 2 {
		t.Errorf("facets = %+v", facets)
	}

	if res, _, _ := idx.Search("åtkomst service", 10); len(res) != 1 || res[0].Path != "/a.md" {
		t.Errorf("all words must match: %+v", res)
	}
	if res, _, _ := idx.Search("service", 10); len(res) != 2 {
		t.Errorf("tag words are searchable: %+v", res)
	}

	idx.Upsert(Document{Path: "/c.md", Title: "Ordlista", Content: "Nu om auktorisering."})
	idx.Delete("/a.md")
	if res, _, _ := idx.Search("auktorisering", 10); len(res) != 2 || res[0].Path == "/a.md" {
		t.Errorf("after upsert/delete: %+v", res)
	}
}
