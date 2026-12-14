package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// static serves the web UI, and falls back to files in the wiki so notes can
// use root-relative links such as <img src="/assets/diagram.svg">. The UI
// wins when a path exists in both. Navigating to a note's path
// (/adr/adr.md) loads the UI, which then opens that note.
func (s *Server) static() http.Handler {
	ui := http.FileServerFS(s.ui)
	wikiFS := s.wiki.FS()
	wikiFiles := http.FileServerFS(wikiFS)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			noCache(w)
			ui.ServeHTTP(w, r)
			return
		}
		if info, err := fs.Stat(s.ui, name); err == nil && !info.IsDir() {
			noCache(w)
			ui.ServeHTTP(w, r)
			return
		}
		if strings.EqualFold(path.Ext(name), ".md") && isNavigation(r) {
			noCache(w)
			http.ServeFileFS(w, r, s.ui, "index.html")
			return
		}
		if s.wiki.Ignored(name, false) {
			http.NotFound(w, r)
			return
		}
		if info, err := fs.Stat(wikiFS, name); err == nil && info.Mode().IsRegular() {
			w.Header().Set("Content-Security-Policy", wikiFileCSP)
			w.Header().Set("Cache-Control", "no-cache")
			wikiFiles.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

// isNavigation: the browser is loading a page, not an image or fetch.
func isNavigation(r *http.Request) bool {
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode == "navigate"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// noCache makes the browser revalidate UI files, so a rebuilt zwiki is
// picked up on reload.
func noCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-cache")
}
