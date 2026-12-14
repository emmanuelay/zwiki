// Package server is zwiki's HTTP layer: the JSON API, live updates over
// server-sent events, and the web UI. All wiki logic lives in package wiki.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/emmanuelay/zwiki/internal/render"
	"github.com/emmanuelay/zwiki/internal/wiki"
)

type Options struct {
	// LocalOnly: only accept requests addressed to localhost (protects
	// against DNS rebinding). On when listening on a loopback address.
	LocalOnly bool
	// Verbose logs every API request, not just changes.
	Verbose bool
	// Version is shown in /api/config.
	Version string
}

type Server struct {
	wiki   *wiki.Wiki
	ui     fs.FS
	opts   Options
	bootID string
}

// New builds the handler for a wiki. ui is the web UI's files.
func New(w *wiki.Wiki, ui fs.FS, opts Options) http.Handler {
	s := &Server{wiki: w, ui: ui, opts: opts, bootID: strconv.FormatInt(time.Now().UnixNano(), 36)}

	api := http.NewServeMux()
	api.HandleFunc("GET /api/config", s.config)
	api.HandleFunc("GET /api/tree", s.tree)
	api.HandleFunc("GET /api/notes/{path...}", s.getNote)
	api.HandleFunc("PUT /api/notes/{path...}", s.saveNote)
	api.HandleFunc("DELETE /api/notes/{path...}", s.deleteNote)
	api.HandleFunc("POST /api/notes", s.createNote)
	api.HandleFunc("POST /api/move", s.move)
	api.HandleFunc("POST /api/folders", s.createFolder)
	api.HandleFunc("DELETE /api/folders/{path...}", s.deleteFolder)
	api.HandleFunc("GET /api/search", s.search)
	api.HandleFunc("GET /api/tags", s.tags)
	api.HandleFunc("GET /api/templates", s.templates)
	api.HandleFunc("GET /api/links/broken", s.brokenLinks)
	api.HandleFunc("POST /api/diagram", s.diagram)
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})

	mux := http.NewServeMux()
	mux.Handle("GET /api/events", http.HandlerFunc(s.events)) // long-lived, no timeout
	mux.Handle("/api/", http.TimeoutHandler(api, 60*time.Second, `{"error":"request timed out"}`))
	mux.Handle("/", s.static())

	var h http.Handler = mux
	h = s.logRequests(h)
	h = sameOrigin(h)
	if opts.LocalOnly {
		h = localHostOnly(h)
	}
	h = securityHeaders(h)
	return recoverPanics(h)
}

// --- Handlers ---

func (s *Server) config(w http.ResponseWriter, r *http.Request) {
	cfg := s.wiki.Config
	writeJSON(w, http.StatusOK, map[string]any{
		"title":        cfg.Title,
		"home":         homePath(cfg.Home),
		"readOnly":     cfg.ReadOnly,
		"hasTemplates": cfg.Templates != "",
		"version":      s.opts.Version,
	})
}

func homePath(h string) string {
	if h == "" {
		return ""
	}
	return "/" + h
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wiki.Tree())
}

func (s *Server) getNote(w http.ResponseWriter, r *http.Request) {
	page, err := s.wiki.Page(r.PathValue("path"))
	if err != nil {
		writeWikiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) saveNote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string            `json:"content"`
		Meta    map[string]string `json:"meta"`
		// Version the editor started from; the save fails with 409 if the
		// file changed since.
		Version string `json:"version"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	page, err := s.wiki.Save(r.PathValue("path"), body.Content, body.Meta, body.Version)
	if err != nil {
		writeWikiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) createNote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path     string `json:"path"`
		Template string `json:"template"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, err := s.wiki.Create(body.Path, body.Template)
	if err != nil {
		writeWikiError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": p})
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request) {
	if err := s.wiki.Delete(r.PathValue("path")); err != nil {
		writeWikiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, err := s.wiki.Move(body.From, body.To)
	if err != nil {
		writeWikiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": p})
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p, err := s.wiki.CreateFolder(body.Path)
	if err != nil {
		writeWikiError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": p})
}

func (s *Server) deleteFolder(w http.ResponseWriter, r *http.Request) {
	if err := s.wiki.DeleteFolder(r.PathValue("path")); err != nil {
		writeWikiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "missing query parameter q")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	results, facets, err := s.wiki.Search(q, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "facets": facets})
}

func (s *Server) tags(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wiki.Tags())
}

func (s *Server) templates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wiki.Templates())
}

func (s *Server) brokenLinks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wiki.BrokenLinks())
}

// diagram: POST /api/diagram?theme=light|dark with Mermaid source as the
// body. Returns SVG, or 422 with the error text.
func (s *Server) diagram(w http.ResponseWriter, r *http.Request) {
	source, err := io.ReadAll(io.LimitReader(r.Body, render.MaxDiagramSource+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading diagram source")
		return
	}
	if len(source) > render.MaxDiagramSource {
		writeError(w, http.StatusRequestEntityTooLarge, "diagram source is too large")
		return
	}
	svg, err := render.Diagram(string(source), r.URL.Query().Get("theme") == "dark")
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(svg)
}

// events streams wiki changes as server-sent events. The first event,
// "hello", carries an id that changes on every restart, so open pages
// reload themselves to pick up a new version of the UI.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := s.wiki.Subscribe()
	defer s.wiki.Unsubscribe(ch)

	fmt.Fprintf(w, "event: hello\ndata: {\"boot\":%q}\n\n", s.bootID)
	flusher.Flush()

	keepalive := time.NewTicker(30 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			flusher.Flush()
		case <-keepalive.C:
			io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// --- JSON helpers ---

const maxJSONBody = 8 << 20

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed encoding response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(data)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeErrorCode(w, code, "", msg)
}

// writeErrorCode adds a machine-readable reason, for statuses that can mean
// more than one thing (409: "exists" or "conflict").
func writeErrorCode(w http.ResponseWriter, code int, reason, msg string) {
	body := map[string]string{"error": msg}
	if reason != "" {
		body["code"] = reason
	}
	data, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(data)
}

// writeWikiError maps wiki errors to status codes. Messages never contain
// absolute paths.
func writeWikiError(w http.ResponseWriter, err error) {
	code, reason := http.StatusInternalServerError, ""
	switch {
	case errors.Is(err, wiki.ErrNotFound):
		code, reason = http.StatusNotFound, "not_found"
	case errors.Is(err, wiki.ErrExists):
		code, reason = http.StatusConflict, "exists"
	case errors.Is(err, wiki.ErrConflict):
		code, reason = http.StatusConflict, "conflict"
	case errors.Is(err, wiki.ErrReadOnly):
		code, reason = http.StatusForbidden, "read_only"
	case errors.Is(err, wiki.ErrInvalid):
		code, reason = http.StatusBadRequest, "invalid"
	}
	if code == http.StatusInternalServerError {
		log.Printf("error: %v", err)
	}
	writeErrorCode(w, code, reason, err.Error())
}
