// Package watch notices changes in the wiki folder (from any editor, git,
// sync tools...) and hands them to the wiki in debounced batches.
package watch

import (
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emmanuelay/zwiki/internal/catalog"
	"github.com/fsnotify/fsnotify"
)

// Target receives changes. *wiki.Wiki implements it.
type Target interface {
	// Sync re-reads whatever changed; called once per batch of note changes.
	Sync() (catalog.Changes, error)
	// AssetsChanged gets the wiki-relative paths of other changed files.
	AssetsChanged(paths []string)
	// Ignored reports paths to leave alone.
	Ignored(rel string, isDir bool) bool
}

type Watcher struct {
	fs       *fsnotify.Watcher
	root     string
	target   Target
	debounce time.Duration

	mu     sync.Mutex
	timer  *time.Timer
	dirty  bool
	assets map[string]struct{}

	done chan struct{}
}

// Start watches dir and every folder in it.
func Start(dir string, target Target, debounce time.Duration) (*Watcher, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("failed to create file watcher: %w", err)
	}
	w := &Watcher{
		fs: fsw, root: abs, target: target, debounce: debounce,
		assets: map[string]struct{}{}, done: make(chan struct{}),
	}
	if err := w.addRecursive(abs); err != nil {
		fsw.Close()
		return nil, fmt.Errorf("failed to watch folders: %w", err)
	}
	go w.loop()
	return w, nil
}

func (w *Watcher) Close() error {
	close(w.done)
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
	}
	w.mu.Unlock()
	return w.fs.Close()
}

func (w *Watcher) addRecursive(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if rel := w.rel(p); rel != "" && w.target.Ignored(rel, true) {
			return filepath.SkipDir
		}
		return w.fs.Add(p)
	})
}

func (w *Watcher) loop() {
	for {
		select {
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			w.record(ev)
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			log.Printf("watch: %v", err)
		case <-w.done:
			return
		}
	}
}

// rel turns an absolute path into a wiki-relative one ("adr/adr.md").
func (w *Watcher) rel(abs string) string {
	r, err := filepath.Rel(w.root, abs)
	if err != nil || r == "." || strings.HasPrefix(r, "..") {
		return ""
	}
	return filepath.ToSlash(r)
}

func (w *Watcher) record(ev fsnotify.Event) {
	if ev.Op == fsnotify.Chmod {
		return // Spotlight, backups and the like
	}
	rel := w.rel(ev.Name)
	if rel == "" {
		return
	}
	isDir := false
	if info, err := os.Stat(ev.Name); err == nil {
		isDir = info.IsDir()
	}
	if w.target.Ignored(rel, isDir) {
		return
	}

	var dirty bool
	var asset string
	switch {
	case isDir:
		if ev.Has(fsnotify.Create) {
			if err := w.addRecursive(ev.Name); err != nil {
				log.Printf("watch: failed to watch %s: %v", rel, err)
			}
		}
		dirty = true
	case strings.EqualFold(filepath.Ext(rel), ".md"):
		dirty = true
	case ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename):
		// Gone, so we can't tell a folder from a file: check both
		dirty, asset = true, rel
	default:
		asset = rel
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.dirty = w.dirty || dirty
	if asset != "" {
		w.assets[asset] = struct{}{}
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(w.debounce, w.flush)
}

func (w *Watcher) flush() {
	w.mu.Lock()
	dirty := w.dirty
	assets := make([]string, 0, len(w.assets))
	for a := range w.assets {
		assets = append(assets, a)
	}
	w.dirty = false
	w.assets = map[string]struct{}{}
	w.mu.Unlock()

	select {
	case <-w.done:
		return
	default:
	}
	if dirty {
		if _, err := w.target.Sync(); err != nil {
			log.Printf("watch: failed to reload the wiki: %v", err)
		}
	}
	sort.Strings(assets)
	w.target.AssetsChanged(assets)
}
