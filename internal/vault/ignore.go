package vault

import (
	"bufio"
	"io"
	"regexp"
	"strings"
)

// Ignore decides which files zwiki hides. It always hides dot-files and
// node_modules, and adds .gitignore-style patterns on top:
//
//	drafts/        a folder named drafts, anywhere
//	/build         build at the wiki root only
//	*.tmp.md       matching names anywhere
//	docs/**/old    ** spans folders
//	!keep.md       un-ignore something an earlier pattern hid
//
// This is the common subset of .gitignore; it doesn't read nested
// .gitignore files.
type Ignore struct {
	rules []ignoreRule
}

type ignoreRule struct {
	re      *regexp.Regexp
	negate  bool
	dirOnly bool
}

var builtinIgnored = map[string]bool{"node_modules": true}

// NewIgnore compiles patterns; invalid ones are skipped.
func NewIgnore(patterns []string) *Ignore {
	ig := &Ignore{}
	for _, p := range patterns {
		ig.add(p)
	}
	return ig
}

// AddFrom adds patterns from a .gitignore-style file.
func (ig *Ignore) AddFrom(r io.Reader) error {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		ig.add(sc.Text())
	}
	return sc.Err()
}

func (ig *Ignore) add(p string) {
	p = strings.TrimRight(p, " \t\r")
	if p == "" || strings.HasPrefix(p, "#") {
		return
	}
	rule := ignoreRule{}
	if strings.HasPrefix(p, "!") {
		rule.negate = true
		p = p[1:]
	}
	if strings.HasSuffix(p, "/") {
		rule.dirOnly = true
		p = strings.TrimRight(p, "/")
	}
	anchored := strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return
	}
	expr := globToRegexp(p)
	if anchored {
		expr = "^" + expr + "$"
	} else {
		expr = "^(?:.*/)?" + expr + "$"
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return
	}
	rule.re = re
	ig.rules = append(ig.rules, rule)
}

// Match reports whether rel (wiki-relative, "/"-separated) is ignored,
// either itself or because one of its parent folders is.
func (ig *Ignore) Match(rel string, isDir bool) bool {
	rel = strings.Trim(rel, "/")
	if rel == "" || rel == "." {
		return false
	}
	parts := strings.Split(rel, "/")
	for i := range parts {
		dir := i < len(parts)-1 || isDir
		if strings.HasPrefix(parts[i], ".") || (dir && builtinIgnored[parts[i]]) {
			return true
		}
		if ig.matchOne(strings.Join(parts[:i+1], "/"), dir) {
			return true
		}
	}
	return false
}

func (ig *Ignore) matchOne(rel string, isDir bool) bool {
	if ig == nil {
		return false
	}
	ignored := false
	for _, r := range ig.rules {
		if r.dirOnly && !isDir {
			continue
		}
		if r.re.MatchString(rel) {
			ignored = !r.negate
		}
	}
	return ignored
}

func globToRegexp(glob string) string {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch {
		case strings.HasPrefix(glob[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "/**") && i+3 == len(glob):
			b.WriteString("(?:/.*)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			if j := strings.IndexByte(glob[i:], ']'); j > 0 {
				b.WriteString(glob[i : i+j+1])
				i += j
			} else {
				b.WriteString(`\[`)
			}
		case c == '\\' && i+1 < len(glob):
			i++
			b.WriteString(regexp.QuoteMeta(string(glob[i])))
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}
