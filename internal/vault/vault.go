// Package vault is zwiki's only door to the filesystem. Every path is
// wiki-relative ("adr/adr.md") and goes through os.Root, so nothing outside
// the wiki folder can be read, written or removed, whatever the caller passes.
package vault

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

var (
	// ErrInvalidPath: the path is empty, absolute after cleaning, escapes the
	// wiki, or names a hidden or ignored file.
	ErrInvalidPath = errors.New("invalid path")
	// ErrNotNote: the path doesn't end in .md.
	ErrNotNote = errors.New("not a markdown note")
)

type Vault struct {
	dir    string
	root   *os.Root
	ignore *Ignore
}

// Open opens dir as a wiki. ignore may be nil (then only the built-in rules
// apply: hidden files and node_modules).
func Open(dir string, ignore *Ignore) (*Vault, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if ignore == nil {
		ignore = NewIgnore(nil)
	}
	return &Vault{dir: dir, root: root, ignore: ignore}, nil
}

func (v *Vault) Close() error { return v.root.Close() }

// Dir is the wiki folder as given to Open. Only for display and for the
// file watcher; all file access goes through the vault's methods.
func (v *Vault) Dir() string { return v.dir }

// FS exposes the wiki read-only, confined to its folder.
func (v *Vault) FS() fs.FS { return v.root.FS() }

// Ignored reports whether a wiki-relative path is hidden from zwiki.
func (v *Vault) Ignored(rel string, isDir bool) bool { return v.ignore.Match(rel, isDir) }

// Clean turns an API path ("/adr/adr.md", "adr\\x.md", "./a/../b.md") into a
// clean wiki-relative path ("adr/adr.md"). It refuses paths that leave the
// wiki, the wiki root itself, and hidden or ignored names.
func (v *Vault) Clean(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" || strings.ContainsRune(p, 0) {
		return "", ErrInvalidPath
	}
	// Reject ".." before cleaning: "/a/../../x" must fail, not become "x".
	if slices.Contains(strings.Split(p, "/"), "..") {
		return "", ErrInvalidPath
	}
	rel := strings.TrimPrefix(path.Clean("/"+p), "/")
	if rel == "" {
		return "", ErrInvalidPath
	}
	for part := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return "", ErrInvalidPath
		}
	}
	if v.ignore.Match(rel, false) {
		return "", ErrInvalidPath
	}
	return rel, nil
}

// CleanNote is Clean for note paths: they must end in .md.
func (v *Vault) CleanNote(p string) (string, error) {
	rel, err := v.Clean(p)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(path.Ext(rel), ".md") {
		return "", ErrNotNote
	}
	return rel, nil
}

func (v *Vault) ReadFile(rel string) ([]byte, error) { return v.root.ReadFile(rel) }

func (v *Vault) Stat(rel string) (fs.FileInfo, error) { return v.root.Stat(rel) }

// WriteFile replaces a file atomically: it writes a temporary file next to it
// and renames it into place, so a crash never leaves a half-written note.
func (v *Vault) WriteFile(rel string, data []byte) error {
	if err := v.root.MkdirAll(path.Dir(rel), 0o755); err != nil {
		return err
	}
	perm := fs.FileMode(0o644)
	if info, err := v.root.Stat(rel); err == nil {
		perm = info.Mode().Perm()
	}
	tmp := path.Join(path.Dir(rel), "."+path.Base(rel)+"."+randomSuffix()+".tmp")
	f, err := v.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		v.root.Remove(tmp)
		return err
	}
	if err := v.root.Rename(tmp, rel); err != nil {
		v.root.Remove(tmp)
		return err
	}
	return nil
}

// CreateFile writes a new file, failing with fs.ErrExist if it's there.
func (v *Vault) CreateFile(rel string, data []byte) error {
	if err := v.root.MkdirAll(path.Dir(rel), 0o755); err != nil {
		return err
	}
	f, err := v.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	return errors.Join(werr, f.Close())
}

func (v *Vault) Mkdir(rel string) error { return v.root.MkdirAll(rel, 0o755) }

// Remove deletes a file.
func (v *Vault) Remove(rel string) error {
	info, err := v.root.Stat(rel)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%w: %s is a folder", ErrInvalidPath, rel)
	}
	return v.root.Remove(rel)
}

// RemoveAll deletes a folder and everything in it. Clean never returns the
// wiki root, so this can't empty the whole wiki.
func (v *Vault) RemoveAll(rel string) error {
	if rel == "" || rel == "." {
		return ErrInvalidPath
	}
	info, err := v.root.Stat(rel)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a folder", ErrInvalidPath, rel)
	}
	return v.root.RemoveAll(rel)
}

// Move renames a file or folder. It never overwrites: if the destination
// exists it fails with fs.ErrExist.
func (v *Vault) Move(from, to string) error {
	if from == to {
		return nil
	}
	if strings.HasPrefix(to+"/", from+"/") {
		return fmt.Errorf("%w: can't move a folder into itself", ErrInvalidPath)
	}
	if _, err := v.root.Lstat(from); err != nil {
		return err
	}
	// Allow a case-only rename ("readme.md" -> "README.md") on
	// case-insensitive filesystems, where the destination "exists".
	if _, err := v.root.Lstat(to); err == nil && !strings.EqualFold(from, to) {
		return fs.ErrExist
	}
	if err := v.root.MkdirAll(path.Dir(to), 0o755); err != nil {
		return err
	}
	return v.root.Rename(from, to)
}

// Walk visits every file and folder that isn't hidden or ignored, with
// wiki-relative paths. Ignored folders are skipped entirely.
func (v *Vault) Walk(fn func(rel string, d fs.DirEntry) error) error {
	return fs.WalkDir(v.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// Unreadable entries are skipped rather than failing the whole walk
			if d != nil && d.IsDir() && p != "." {
				return fs.SkipDir
			}
			return nil
		}
		if p == "." {
			return nil
		}
		if v.ignore.Match(p, d.IsDir()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return fn(p, d)
	})
}

func randomSuffix() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}
