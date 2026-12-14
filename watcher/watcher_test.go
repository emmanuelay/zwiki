package watcher_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/emmanuelay/zwiki/nodes"
	"github.com/emmanuelay/zwiki/search"
	"github.com/emmanuelay/zwiki/watcher"
)

func newWatcher(t *testing.T) (string, *watcher.Watcher, chan watcher.Event) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "adr"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "adr", "adr.md"), []byte("# ADR"), 0o644); err != nil {
		t.Fatal(err)
	}

	idx, err := search.NewIndex()
	if err != nil {
		t.Fatal(err)
	}
	w, err := watcher.New(root, nodes.NewFileSystemRepository(root), idx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })

	ch := w.Subscribe()
	// Give the watcher a moment to settle before the test makes changes
	time.Sleep(100 * time.Millisecond)
	return root, w, ch
}

func waitFor(t *testing.T, ch chan watcher.Event, eventType string) watcher.Event {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type == eventType {
				return ev
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s event", eventType)
		}
	}
}

func TestWatcherReportsChangedDocument(t *testing.T) {
	root, _, ch := newWatcher(t)

	if err := os.WriteFile(filepath.Join(root, "adr", "adr.md"), []byte("# ADR\n\nchanged"), 0o644); err != nil {
		t.Fatal(err)
	}

	ev := waitFor(t, ch, watcher.EventTreeChanged)
	if want := []string{"/adr/adr.md"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("paths = %v, want %v", ev.Paths, want)
	}
}

func TestWatcherReportsChangedAsset(t *testing.T) {
	root, _, ch := newWatcher(t)

	if err := os.WriteFile(filepath.Join(root, "assets", "diagram.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	ev := waitFor(t, ch, watcher.EventAssetsChanged)
	if want := []string{"/assets/diagram.svg"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("paths = %v, want %v", ev.Paths, want)
	}
}

func TestWatcherWatchesNewFolders(t *testing.T) {
	root, _, ch := newWatcher(t)

	if err := os.MkdirAll(filepath.Join(root, "new"), 0o755); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ch, watcher.EventTreeChanged)

	if err := os.WriteFile(filepath.Join(root, "new", "note.md"), []byte("# Note"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := waitFor(t, ch, watcher.EventTreeChanged)
	if want := []string{"/new/note.md"}; !reflect.DeepEqual(ev.Paths, want) {
		t.Errorf("paths = %v, want %v", ev.Paths, want)
	}
}

func TestWatcherIgnoresHiddenFiles(t *testing.T) {
	root, _, ch := newWatcher(t)

	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-ch:
		t.Fatalf("unexpected %s event for hidden file: %v", ev.Type, ev.Paths)
	case <-time.After(800 * time.Millisecond):
	}
}
