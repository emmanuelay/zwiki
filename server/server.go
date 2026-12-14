package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/emmanuelay/zwiki/models"
	"github.com/emmanuelay/zwiki/nodes"
	assets "github.com/emmanuelay/zwiki/public"
	"github.com/emmanuelay/zwiki/search"
	"github.com/emmanuelay/zwiki/watcher"
	"github.com/go-chi/chi"
	"github.com/go-chi/chi/middleware"
)

type Api struct {
	port    int
	root    string
	bootID  string
	repo    nodes.Repository
	search  *search.Index
	watcher *watcher.Watcher
}

func NewApi(port int, root string, repo nodes.Repository, searchIndex *search.Index, w *watcher.Watcher) *Api {
	return &Api{
		port:    port,
		root:    root,
		bootID:  fmt.Sprintf("%x", time.Now().UnixNano()),
		repo:    repo,
		search:  searchIndex,
		watcher: w,
	}
}

func (api *Api) Serve() {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)

	r.Route("/api", func(apiRouter chi.Router) {
		// SSE endpoint without timeout (long-lived connection)
		apiRouter.Get("/events", api.SSEHandler)

		// REST endpoints with timeout
		apiRouter.Group(func(gr chi.Router) {
			gr.Use(middleware.Timeout(60 * time.Second))
			gr.Get("/all", api.GetAll)
			gr.Get("/get", api.GetNode)
			gr.Put("/update", api.UpdateNode)
			gr.Post("/create", api.CreateNode)
			gr.Delete("/delete", api.DeleteNode)
			gr.Get("/search", api.Search)
			gr.Get("/tags", api.GetTags)
			gr.Post("/diagram", api.RenderDiagramHandler)
			gr.Put("/rename", api.RenameNode)
			gr.Post("/create-folder", api.CreateFolder)
			gr.Delete("/folder", api.DeleteFolder)
			gr.Put("/rename-folder", api.RenameFolder)
		})
	})

	r.Handle("/*", StaticHandler(assets.Public, os.DirFS(api.root)))

	fmt.Printf("Listning on http://localhost:%d ... \n", api.port)
	if err := http.ListenAndServe(fmt.Sprintf(":%d", api.port), r); err != nil {
		log.Fatal(err)
	}
}

// StaticHandler serves the embedded web UI, falling back to files in the wiki
// root so documents can reference assets with root-relative paths such as
// <img src="/assets/diagram.svg">. The UI wins when a path exists in both.
// From the wiki, only regular files are served: no directory listings and
// nothing under a dot-prefixed path (.git, .env, ...).
func StaticHandler(ui fs.FS, wiki fs.FS) http.Handler {
	uiServer := http.FileServer(http.FS(ui))
	wikiServer := http.FileServer(http.FS(wiki))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			uiServer.ServeHTTP(w, r)
			return
		}

		if info, err := fs.Stat(ui, name); err == nil && !info.IsDir() {
			uiServer.ServeHTTP(w, r)
			return
		}

		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}

		if info, err := fs.Stat(wiki, name); err == nil && info.Mode().IsRegular() {
			wikiServer.ServeHTTP(w, r)
			return
		}

		uiServer.ServeHTTP(w, r)
	})
}

func (a *Api) GetAll(w http.ResponseWriter, r *http.Request) {
	nodes, err := a.repo.GetAll(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "getAll failed")
		return
	}

	respondWithJSON(w, 200, nodes)
}

func (a *Api) GetNode(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("node")
	slug = strings.TrimSpace(slug)

	if len(slug) == 0 {
		respondWithError(w, http.StatusBadRequest, "invalid slug")
		return
	}

	node, err := a.repo.GetNode(r.Context(), slug)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed retrieving node '%v': %v", slug, err.Error()))
		return
	}

	respondWithJSON(w, http.StatusOK, map[string]interface{}{"status": "getNode", "data": node})
}

func (a *Api) UpdateNode(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("node")
	slug = strings.TrimSpace(slug)

	if len(slug) == 0 {
		respondWithError(w, http.StatusBadRequest, "invalid slug")
		return
	}

	var payload struct {
		Content string            `json:"content"`
		Meta    map[string]string `json:"meta"`
	}

	err := json.NewDecoder(r.Body).Decode(&payload)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	node, err := a.repo.GetNode(r.Context(), slug)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed retrieving node '%v': %v", slug, err.Error()))
		return
	}

	node.Content = payload.Content
	node.Meta = payload.Meta

	if err := a.repo.UpdateNode(r.Context(), slug, node); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed updating node '%v': %v", slug, err.Error()))
		return
	}

	a.search.IndexNode(node)

	respondWithJSON(w, http.StatusOK, map[string]interface{}{"status": "updateNode", "data": node})
}

func (a *Api) CreateNode(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Path     string `json:"path"`
		Filename string `json:"filename"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	filename := strings.TrimSpace(payload.Filename)
	if filename == "" {
		respondWithError(w, http.StatusBadRequest, "filename is required")
		return
	}

	if !strings.HasSuffix(filename, ".md") {
		filename += ".md"
	}

	nodePath := payload.Path + "/" + filename

	if err := a.repo.CreateNode(r.Context(), nodePath, models.Node{}); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed creating node: %v", err))
		return
	}

	node, err := a.repo.GetNode(r.Context(), nodePath)
	if err == nil {
		a.search.IndexNode(node)
	}

	respondWithJSON(w, http.StatusOK, map[string]interface{}{"status": "createNode", "path": nodePath})
}

func (a *Api) DeleteNode(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("node"))
	if path == "" {
		respondWithError(w, http.StatusBadRequest, "missing node path")
		return
	}

	if err := a.repo.DeleteNode(r.Context(), path, models.Node{}); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed deleting node: %v", err))
		return
	}

	a.search.DeleteNode(path)

	respondWithJSON(w, http.StatusOK, map[string]string{"status": "deleteNode"})
}

func (a *Api) RenameNode(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		OldPath string `json:"oldPath"`
		NewPath string `json:"newPath"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	if payload.OldPath == "" || payload.NewPath == "" {
		respondWithError(w, http.StatusBadRequest, "oldPath and newPath are required")
		return
	}

	if err := a.repo.RenameNode(r.Context(), payload.OldPath, payload.NewPath); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed renaming node: %v", err))
		return
	}

	a.search.DeleteNode(payload.OldPath)
	node, err := a.repo.GetNode(r.Context(), payload.NewPath)
	if err == nil {
		a.search.IndexNode(node)
	}

	respondWithJSON(w, http.StatusOK, map[string]interface{}{"status": "renameNode", "newPath": payload.NewPath})
}

func (a *Api) CreateFolder(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	name := strings.TrimSpace(payload.Name)
	if name == "" {
		respondWithError(w, http.StatusBadRequest, "folder name is required")
		return
	}

	folderPath := payload.Path + "/" + name

	if err := a.repo.CreateFolder(r.Context(), folderPath); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed creating folder: %v", err))
		return
	}

	respondWithJSON(w, http.StatusOK, map[string]string{"status": "createFolder"})
}

func (a *Api) DeleteFolder(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		respondWithError(w, http.StatusBadRequest, "missing folder path")
		return
	}

	if err := a.repo.DeleteFolder(r.Context(), path); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed deleting folder: %v", err))
		return
	}

	respondWithJSON(w, http.StatusOK, map[string]string{"status": "deleteFolder"})
}

func (a *Api) RenameFolder(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		OldPath string `json:"oldPath"`
		NewPath string `json:"newPath"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	if payload.OldPath == "" || payload.NewPath == "" {
		respondWithError(w, http.StatusBadRequest, "oldPath and newPath are required")
		return
	}

	if err := a.repo.RenameFolder(r.Context(), payload.OldPath, payload.NewPath); err != nil {
		respondWithError(w, http.StatusBadRequest, fmt.Sprintf("failed renaming folder: %v", err))
		return
	}

	respondWithJSON(w, http.StatusOK, map[string]interface{}{"status": "renameFolder", "newPath": payload.NewPath})
}

func (a *Api) Search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) == 0 {
		respondWithError(w, http.StatusBadRequest, "missing query parameter 'q'")
		return
	}

	results, facets, err := a.search.Search(q, 20)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, fmt.Sprintf("search failed: %v", err))
		return
	}

	response := map[string]interface{}{"results": results}
	if facets != nil {
		response["facets"] = facets
	}
	respondWithJSON(w, http.StatusOK, response)
}

func (a *Api) GetTags(w http.ResponseWriter, r *http.Request) {
	folder, err := a.repo.GetAll(r.Context())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed loading nodes")
		return
	}

	tagSet := map[string]bool{}
	allNodes := flattenFolder(folder)
	for _, n := range allNodes {
		if n.Meta == nil {
			continue
		}
		if tags, ok := n.Meta["tags"]; ok {
			for _, t := range strings.Split(tags, ",") {
				t = strings.TrimSpace(t)
				if t != "" {
					tagSet[t] = true
				}
			}
		}
	}

	tags := make([]string, 0, len(tagSet))
	for t := range tagSet {
		tags = append(tags, t)
	}
	sort.Strings(tags)

	respondWithJSON(w, http.StatusOK, map[string]interface{}{"tags": tags})
}

func (a *Api) SSEHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		respondWithError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}

	ch := a.watcher.Subscribe()
	defer a.watcher.Unsubscribe(ch)

	// Tell the client which server instance it's talking to. When zwiki is
	// restarted (e.g. by air during `make develop`) the browser reconnects,
	// sees a new boot id and reloads the page to pick up the new UI.
	fmt.Fprintf(w, "event: hello\ndata: {\"boot\":%q}\n\n", a.bootID)
	flusher.Flush()

	// Comment lines keep proxies and the browser from timing out an idle stream
	keepalive := time.NewTicker(30 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, data)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func flattenFolder(folder models.Folder) []models.Node {
	var result []models.Node
	result = append(result, folder.Nodes...)
	for _, sub := range folder.Folders {
		result = append(result, flattenFolder(sub)...)
	}
	return result
}

func respondWithError(w http.ResponseWriter, code int, msg string) {
	respondWithJSON(w, code, map[string]string{"error": msg})
}

func respondWithJSON(w http.ResponseWriter, code int, payload interface{}) {
	response, err := json.MarshalIndent(payload, "", "\t")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(fmt.Sprintf("failed marshalling payload: %v", err.Error())))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(response)
}
