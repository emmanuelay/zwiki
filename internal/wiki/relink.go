package wiki

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/emmanuelay/zwiki/internal/note"
)

// After a move, relative links can point at the wrong place: links to the
// moved note (or anything in a moved folder), and links from a moved note to
// everything else. relink fixes exactly the links the move broke and leaves
// every other byte alone.

var (
	scheme         = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	encodedUnicode = regexp.MustCompile(`%[89a-fA-F][0-9a-fA-F]`)
)

// mover maps paths from before a move to after it.
type mover struct{ src, dst string }

func (m mover) apply(p string) (string, bool) {
	switch {
	case p == m.src:
		return m.dst, true
	case strings.HasPrefix(p, m.src+"/"):
		return m.dst + p[len(m.src):], true
	}
	return p, false
}

// relink rewrites links in every note after src moved to dst. before lists
// the notes as they were before the move. It returns the notes it changed
// (their paths after the move).
func (w *Wiki) relink(src, dst string, before []string) []string {
	m := mover{src, dst}
	exact := make(map[string]bool, len(before))
	lower := make(map[string]string, len(before))
	for _, p := range before {
		exact[p] = true
		if _, ok := lower[strings.ToLower(p)]; !ok {
			lower[strings.ToLower(p)] = p
		}
	}
	// target finds what a link pointed at before the move: a note, or any
	// other file (an image), now possibly moved.
	target := func(p string) (string, bool) {
		if exact[p] {
			return p, true
		}
		if t, ok := lower[strings.ToLower(p)]; ok {
			return t, true
		}
		now, _ := m.apply(p)
		if _, err := w.vault.Stat(now); err == nil {
			return p, true
		}
		return "", false
	}

	var changed []string
	for _, oldPath := range before {
		newPath, _ := m.apply(oldPath)
		data, err := w.vault.ReadFile(newPath)
		if err != nil {
			continue
		}
		out, n := note.RewriteLinks(data, func(dest string, angle bool) (string, bool) {
			return fixLink(dest, angle, oldPath, newPath, m, target)
		})
		if n == 0 {
			continue
		}
		if err := w.vault.WriteFile(newPath, out); err != nil {
			continue
		}
		changed = append(changed, newPath)
	}
	return changed
}

// fixLink returns the new destination for a link written in the note that
// was at oldFrom and is now at newFrom, or false if the link still works (or
// isn't a link to a file in the wiki).
func fixLink(dest string, angle bool, oldFrom, newFrom string, m mover, target func(string) (string, bool)) (string, bool) {
	if dest == "" || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "//") || scheme.MatchString(dest) {
		return "", false
	}
	raw, suffix := dest, ""
	if i := strings.IndexAny(dest, "#?"); i >= 0 {
		raw, suffix = dest[:i], dest[i:]
	}
	p := raw
	if !angle {
		if d, err := url.PathUnescape(raw); err == nil {
			p = d
		}
	}
	absolute := strings.HasPrefix(p, "/")

	was := resolve(p, oldFrom)
	if was == "" {
		return "", false
	}
	t, ok := target(was)
	if !ok {
		return "", false // broken before the move: not ours to fix
	}
	want, _ := m.apply(t)
	if now := resolve(p, newFrom); strings.EqualFold(now, want) {
		return "", false // still points at the same file
	}

	var next string
	if absolute {
		next = "/" + want
	} else {
		next = relativePath(path.Dir(newFrom), want)
	}
	switch {
	case angle:
	case encodedUnicode.MatchString(raw):
		// Written fully encoded ("%C3%B6"): keep it that way
		next = escapeAll(next)
	default:
		next = escapeMinimal(next)
	}
	return next + suffix, true
}

// resolve turns a link path into a wiki path, as the renderer does; "" if it
// leaves the wiki.
func resolve(p, from string) string {
	var full string
	if strings.HasPrefix(p, "/") {
		full = path.Clean(p)
	} else {
		full = path.Join("/", path.Dir("/"+from), p)
	}
	full = strings.TrimPrefix(full, "/")
	if full == "" || full == "." || strings.HasPrefix(full, "../") {
		return ""
	}
	return full
}

// relativePath is the link from a note in folder dir ("" or "." for the root)
// to target: "../b/c.md".
func relativePath(dir, target string) string {
	var from []string
	if dir != "" && dir != "." {
		from = strings.Split(dir, "/")
	}
	to := strings.Split(target, "/")
	i := 0
	for i < len(from) && i < len(to)-1 && from[i] == to[i] {
		i++
	}
	return strings.Repeat("../", len(from)-i) + strings.Join(to[i:], "/")
}

// escapeMinimal escapes only what would end or break a link destination, so
// names stay readable: "Möte (1).md" -> "Möte%20%281%29.md".
var minimal = strings.NewReplacer("%", "%25", " ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E")

func escapeMinimal(p string) string { return minimal.Replace(p) }

// escapeAll percent-encodes each segment, for links that were written that way.
func escapeAll(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		if s != ".." {
			parts[i] = url.PathEscape(s)
		}
	}
	return strings.Join(parts, "/")
}
