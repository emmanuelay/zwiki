package note

import (
	"bytes"
	"regexp"
)

// RewriteFunc gets a link destination as written (without <angle brackets>;
// angle reports whether it had them) and returns its replacement, or false
// to leave it alone.
type RewriteFunc func(dest string, angle bool) (string, bool)

var (
	fenceLine  = regexp.MustCompile(`^ {0,3}(` + "`{3,}|~{3,}" + `)`)
	refDefLine = regexp.MustCompile(`^ {0,3}\[([^\]^][^\]]*)\]:[ \t]*`)
)

// RewriteLinks changes link destinations in a markdown file: inline links and
// images ([text](dest), ![alt](dest)) and reference definitions
// ([label]: dest). Frontmatter, fenced code blocks and code spans are left
// alone, and so is everything other than the destinations themselves. It
// returns the new text and how many destinations changed.
func RewriteLinks(src []byte, fn RewriteFunc) ([]byte, int) {
	var out bytes.Buffer
	out.Grow(len(src))
	count := 0

	rest := src
	if fm := frontmatterLen(src); fm > 0 {
		out.Write(src[:fm])
		rest = src[fm:]
	}

	var fence []byte
	for len(rest) > 0 {
		end := bytes.IndexByte(rest, '\n')
		var line []byte
		if end < 0 {
			line, rest = rest, nil
		} else {
			line, rest = rest[:end+1], rest[end+1:]
		}

		if m := fenceLine.FindSubmatch(line); m != nil {
			switch {
			case fence == nil:
				fence = m[1]
			case m[1][0] == fence[0] && len(m[1]) >= len(fence):
				fence = nil
			}
			out.Write(line)
			continue
		}
		if fence != nil {
			out.Write(line)
			continue
		}
		count += rewriteLine(&out, line, fn)
	}
	return out.Bytes(), count
}

// frontmatterLen is the length of a leading "---" YAML block, or 0.
func frontmatterLen(src []byte) int {
	if !bytes.HasPrefix(src, []byte("---\n")) && !bytes.HasPrefix(src, []byte("---\r\n")) {
		return 0
	}
	first := bytes.IndexByte(src, '\n') + 1
	for i := first; i < len(src); {
		end := bytes.IndexByte(src[i:], '\n')
		next := len(src)
		if end >= 0 {
			next = i + end + 1
		}
		if string(bytes.TrimRight(src[i:next], "\r\n")) == "---" {
			return next
		}
		i = next
	}
	return 0
}

func rewriteLine(out *bytes.Buffer, line []byte, fn RewriteFunc) int {
	count := 0
	i := 0
	// A reference definition: [label]: dest "title"
	if m := refDefLine.FindIndex(line); m != nil {
		start := m[1]
		if dest, angle, from, end, ok := scanDestination(line, start, false); ok {
			out.Write(line[:from])
			count += writeDest(out, dest, angle, fn)
			out.Write(line[end:])
			return count
		}
	}

	for i < len(line) {
		c := line[i]
		switch {
		case c == '\\' && i+1 < len(line):
			out.Write(line[i : i+2])
			i += 2
		case c == '`':
			// A code span runs to the next backtick run of the same length
			n := runLen(line, i, '`')
			if close := findRun(line, i+n, '`', n); close >= 0 {
				out.Write(line[i : close+n])
				i = close + n
			} else {
				out.Write(line[i : i+n])
				i += n
			}
		case c == ']' && i+1 < len(line) && line[i+1] == '(':
			start := i + 2
			if dest, angle, from, end, ok := scanDestination(line, start, true); ok {
				out.Write(line[i:from])
				count += writeDest(out, dest, angle, fn)
				// end is just past the destination; the title and ")" follow
				i = end
			} else {
				out.Write(line[i:start])
				i = start
			}
		default:
			out.WriteByte(c)
			i++
		}
	}
	return count
}

// writeDest writes the (possibly rewritten) destination and reports 1 if it
// changed.
func writeDest(out *bytes.Buffer, dest []byte, angle bool, fn RewriteFunc) int {
	repl, ok := fn(string(dest), angle)
	if !ok || repl == string(dest) {
		repl = string(dest)
		ok = false
	}
	if angle {
		out.WriteByte('<')
		out.WriteString(repl)
		out.WriteByte('>')
	} else {
		out.WriteString(repl)
	}
	if ok {
		return 1
	}
	return 0
}

// scanDestination reads a link destination at line[start], after optional
// spaces. It returns the destination without angle brackets, from: where it
// starts (at "<" if any), and end: just past it (past ">" if any). With
// inline set, what follows must be a title or ")".
func scanDestination(line []byte, start int, inline bool) (dest []byte, angle bool, from, end int, ok bool) {
	i := start
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	from = i
	if i < len(line) && line[i] == '<' {
		close := bytes.IndexByte(line[i+1:], '>')
		if close < 0 || bytes.ContainsAny(line[i+1:i+1+close], "<\n") {
			return nil, false, 0, 0, false
		}
		dest, end = line[i+1:i+1+close], i+close+2
		angle = true
	} else {
		depth := 0
		j := i
	scan:
		for j < len(line) {
			switch line[j] {
			case '\\':
				j += 2
				continue
			case '(':
				depth++
			case ')':
				if depth == 0 {
					break scan
				}
				depth--
			case ' ', '\t', '\r', '\n':
				break scan
			}
			j++
		}
		if j > len(line) {
			j = len(line)
		}
		if j == i || depth != 0 {
			return nil, false, 0, 0, false
		}
		dest, end = line[i:j], j
	}
	if !inline {
		return dest, angle, from, end, true
	}
	// What follows: optional spaces, then ")" or a title
	k := end
	for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if k < len(line) && (line[k] == ')' || (k > end && (line[k] == '"' || line[k] == '\'' || line[k] == '('))) {
		return dest, angle, from, end, true
	}
	return nil, false, 0, 0, false
}

func runLen(b []byte, i int, c byte) int {
	n := 0
	for i+n < len(b) && b[i+n] == c {
		n++
	}
	return n
}

// findRun finds the next run of exactly n bytes c at or after i.
func findRun(b []byte, i int, c byte, n int) int {
	for i < len(b) {
		if b[i] != c {
			i++
			continue
		}
		l := runLen(b, i, c)
		if l == n {
			return i
		}
		i += l
	}
	return -1
}
