package note

import (
	"strings"
	"testing"
)

func TestRewriteLinks(t *testing.T) {
	upper := func(dest string, angle bool) (string, bool) {
		if strings.HasPrefix(dest, "http") || strings.HasPrefix(dest, "#") {
			return "", false
		}
		return strings.ToUpper(dest), true
	}
	cases := []struct{ name, in, want string }{
		{"inline", "See [a](x.md) and ![i](img/p.png).", "See [a](X.MD) and ![i](IMG/P.PNG)."},
		{"title kept", `[a](x.md "Title") [b](y.md 'T')`, `[a](X.MD "Title") [b](Y.MD 'T')`},
		{"angle", "[a](<my note.md>)", "[a](<MY NOTE.MD>)"},
		{"spaces inside parens", "[a]( x.md )", "[a]( X.MD )"},
		{"fragment and parens", "[a](x_(1).md#h)", "[a](X_(1).MD#H)"},
		{"external untouched", "[a](https://e.com/x.md) [b](#local)", "[a](https://e.com/x.md) [b](#local)"},
		{"code span", "`[a](x.md)` and [b](y.md) and ``[c](z.md)``", "`[a](x.md)` and [b](Y.MD) and ``[c](z.md)``"},
		{"escaped", `\[a](x.md)`, `\[a](X.MD)`},
		{"not a link", "f(x) and ](  ) and [a](x.md", "f(x) and ](  ) and [a](x.md"},
		{"reference definition", "[ref]: x.md \"T\"\n[^1]: footnote text", "[ref]: X.MD \"T\"\n[^1]: footnote text"},
		{"fenced code", "```\n[a](x.md)\n```\n[b](y.md)\n~~~~md\n[c](z.md)\n```\n~~~~\n", "```\n[a](x.md)\n```\n[b](Y.MD)\n~~~~md\n[c](z.md)\n```\n~~~~\n"},
		{"frontmatter", "---\nlink: \"[a](x.md)\"\n---\n[b](y.md)", "---\nlink: \"[a](x.md)\"\n---\n[b](Y.MD)"},
		{"crlf", "[a](x.md)\r\n[b](y.md)\r\n", "[a](X.MD)\r\n[b](Y.MD)\r\n"},
	}
	for _, c := range cases {
		got, _ := RewriteLinks([]byte(c.in), upper)
		if string(got) != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}

	_, n := RewriteLinks([]byte("[a](x.md) [b](https://e.com) [c](y.md)"), upper)
	if n != 2 {
		t.Errorf("count = %d, want 2", n)
	}
	same := "no links here, just (parens) and [brackets]\n"
	if got, n := RewriteLinks([]byte(same), upper); string(got) != same || n != 0 {
		t.Errorf("unchanged text came back as %q (%d)", got, n)
	}
}
