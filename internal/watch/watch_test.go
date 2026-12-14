package watch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmanuelay/zwiki/internal/config"
	"github.com/emmanuelay/zwiki/internal/wiki"
)

func setup(t *testing.T) (string, chan wiki.Event) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "adr"), 0o755)
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "adr", "adr.md"), []byte("# ADR"), 0o644)

	w, err := wiki.Open(dir, config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	watcher, err := Start(dir, w, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { watcher.Close() })
	ch := w.Subscribe()
	time.Sleep(100 * time.Millisecond)
	return dir, ch
}

func waitFor(t *testing.T, ch chan wiki.Event, typ string) wiki.Event {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case e := <-ch:
			if e.Type == typ {
				return e
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s", typ)
		}
	}
}

func TestChangedNote(t *testing.T) {
	dir, ch := setup(t)
	os.WriteFile(filepath.Join(dir, "adr", "adr.md"), []byte("# ADR, edited"), 0o644)
	if e := waitFor(t, ch, wiki.EventTreeChanged); strings.Join(e.Paths, ",") != "/adr/adr.md" {
		t.Errorf("paths = %v", e.Paths)
	}
}

func TestChangedAsset(t *testing.T) {
	dir, ch := setup(t)
	os.WriteFile(filepath.Join(dir, "assets", "d.svg"), []byte("<svg/>"), 0o644)
	if e := waitFor(t, ch, wiki.EventAssetsChanged); strings.Join(e.Paths, ",") != "/assets/d.svg" {
		t.Errorf("paths = %v", e.Paths)
	}
}

func TestNewFolderIsWatched(t *testing.T) {
	dir, ch := setup(t)
	os.MkdirAll(filepath.Join(dir, "new"), 0o755)
	waitFor(t, ch, wiki.EventTreeChanged)
	time.Sleep(100 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "new", "n.md"), []byte("# N"), 0o644)
	if e := waitFor(t, ch, wiki.EventTreeChanged); strings.Join(e.Paths, ",") != "/new/n.md" {
		t.Errorf("paths = %v", e.Paths)
	}
}

func TestHiddenFilesIgnored(t *testing.T) {
	dir, ch := setup(t)
	os.WriteFile(filepath.Join(dir, ".secret.md"), []byte("x"), 0o644)
	select {
	case e := <-ch:
		t.Errorf("unexpected event %+v", e)
	case <-time.After(300 * time.Millisecond):
	}
}
