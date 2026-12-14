package watcher

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emmanuelay/zwiki/nodes"
	"github.com/emmanuelay/zwiki/search"
	"github.com/fsnotify/fsnotify"
)

// Event types sent to subscribers.
const (
	// EventTreeChanged: markdown files or folders changed; the tree and search
	// index have been reloaded. Paths lists the changed .md files.
	EventTreeChanged = "tree-changed"
	// EventAssetsChanged: other files (images, diagrams, ...) changed.
	EventAssetsChanged = "assets-changed"
)

// Event is broadcast to subscribers. Paths are wiki-relative with a leading
// slash ("/adr/adr.md"), the same form the API uses for node paths.
type Event struct {
	Type  string   `json:"-"`
	Paths []string `json:"paths"`
}

type Watcher struct {
	fsWatcher *fsnotify.Watcher
	rootDir   string
	repo      nodes.Repository
	search    *search.Index

	clients   map[chan Event]struct{}
	clientsMu sync.RWMutex

	debounceMu    sync.Mutex
	debounceTimer *time.Timer
	treeDirty     bool
	pendingDocs   map[string]struct{}
	pendingAssets map[string]struct{}

	done chan struct{}
}

func New(rootDir string, repo nodes.Repository, searchIndex *search.Index) (*Watcher, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve root dir: %w", err)
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("failed to create fsnotify watcher: %w", err)
	}

	w := &Watcher{
		fsWatcher:     fsw,
		rootDir:       absRoot,
		repo:          repo,
		search:        searchIndex,
		clients:       make(map[chan Event]struct{}),
		pendingDocs:   make(map[string]struct{}),
		pendingAssets: make(map[string]struct{}),
		done:          make(chan struct{}),
	}

	if err := w.addRecursive(absRoot); err != nil {
		fsw.Close()
		return nil, fmt.Errorf("failed to watch directories: %w", err)
	}

	go w.loop()

	return w, nil
}

func (w *Watcher) addRecursive(root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			return filepath.SkipDir
		}
		return w.fsWatcher.Add(path)
	})
}

func (w *Watcher) loop() {
	for {
		select {
		case event, ok := <-w.fsWatcher.Events:
			if !ok {
				return
			}
			w.record(event)
		case err, ok := <-w.fsWatcher.Errors:
			if !ok {
				return
			}
			log.Printf("watcher error: %v", err)
		case <-w.done:
			return
		}
	}
}

// relPath turns an absolute path under the root into "/sub/file.md".
func (w *Watcher) relPath(abs string) string {
	rel, err := filepath.Rel(w.rootDir, abs)
	if err != nil {
		return ""
	}
	return "/" + filepath.ToSlash(rel)
}

// record classifies a filesystem event and queues it for the next debounced flush.
func (w *Watcher) record(event fsnotify.Event) {
	// Ignore hidden files/dirs and attribute-only changes (Spotlight, backups, ...)
	if strings.HasPrefix(filepath.Base(event.Name), ".") {
		return
	}
	if event.Op == fsnotify.Chmod {
		return
	}

	rel := w.relPath(event.Name)
	if rel == "" {
		return
	}

	var tree bool
	var doc, asset string

	switch {
	case event.Has(fsnotify.Create) && isDir(event.Name):
		// New folder: watch it (and anything already inside it)
		if err := w.addRecursive(event.Name); err != nil {
			log.Printf("watcher: failed to watch %s: %v", event.Name, err)
		}
		tree = true
	case filepath.Ext(event.Name) == ".md":
		tree, doc = true, rel
	case event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename):
		// Could be a folder (gone, so we can't stat it) or an asset
		tree, asset = true, rel
	default:
		asset = rel
	}

	w.debounceMu.Lock()
	defer w.debounceMu.Unlock()

	if tree {
		w.treeDirty = true
	}
	if doc != "" {
		w.pendingDocs[doc] = struct{}{}
	}
	if asset != "" {
		w.pendingAssets[asset] = struct{}{}
	}

	if w.debounceTimer != nil {
		w.debounceTimer.Stop()
	}
	w.debounceTimer = time.AfterFunc(300*time.Millisecond, w.flush)
}

func isDir(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}

func sortedKeys(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// flush handles everything recorded since the last flush.
func (w *Watcher) flush() {
	w.debounceMu.Lock()
	treeDirty := w.treeDirty
	docs := sortedKeys(w.pendingDocs)
	assets := sortedKeys(w.pendingAssets)
	w.treeDirty = false
	w.pendingDocs = make(map[string]struct{})
	w.pendingAssets = make(map[string]struct{})
	w.debounceMu.Unlock()

	if treeDirty {
		folder, err := w.repo.GetAll(context.Background())
		if err != nil {
			log.Printf("watcher: failed to reload tree: %v", err)
		} else {
			if err := w.search.Rebuild(folder, w.repo); err != nil {
				log.Printf("watcher: failed to rebuild search index: %v", err)
			}
			w.broadcast(Event{Type: EventTreeChanged, Paths: docs})
		}
	}

	if len(assets) > 0 {
		w.broadcast(Event{Type: EventAssetsChanged, Paths: assets})
	}
}

func (w *Watcher) Subscribe() chan Event {
	ch := make(chan Event, 8)
	w.clientsMu.Lock()
	w.clients[ch] = struct{}{}
	w.clientsMu.Unlock()
	return ch
}

func (w *Watcher) Unsubscribe(ch chan Event) {
	w.clientsMu.Lock()
	delete(w.clients, ch)
	w.clientsMu.Unlock()
}

func (w *Watcher) broadcast(event Event) {
	w.clientsMu.RLock()
	defer w.clientsMu.RUnlock()

	for ch := range w.clients {
		select {
		case ch <- event:
		default:
			// Client channel full, skip to avoid blocking
		}
	}
}

func (w *Watcher) Close() error {
	close(w.done)

	w.clientsMu.Lock()
	for ch := range w.clients {
		close(ch)
		delete(w.clients, ch)
	}
	w.clientsMu.Unlock()

	w.debounceMu.Lock()
	if w.debounceTimer != nil {
		w.debounceTimer.Stop()
	}
	w.debounceMu.Unlock()

	return w.fsWatcher.Close()
}
