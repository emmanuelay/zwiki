package nodes

import (
	"regexp"
	"strings"
)

var (
	atxHeading   = regexp.MustCompile(`^ {0,3}#[ \t]+(.+?)(?:[ \t]+#+)?[ \t]*$`)
	codeFence    = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	inlineLink   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	wikiLinkText = regexp.MustCompile(`\[\[([^\]|]+)(?:\|([^\]]+))?\]\]`)
	emphasis     = regexp.MustCompile("[*_`]+")
)

// documentTitle picks a document's display title:
// the frontmatter `title`, else the first level-1 heading, else the filename.
func documentTitle(meta map[string]string, body []byte, filename string) string {
	if t := strings.TrimSpace(meta["title"]); t != "" {
		return t
	}
	if t := firstHeading(body); t != "" {
		return t
	}
	return filename
}

// firstHeading returns the text of the first "# Heading" outside code blocks,
// with simple inline markdown (links, emphasis, code) reduced to plain text.
func firstHeading(body []byte) string {
	var fence string
	for line := range strings.SplitSeq(string(body), "\n") {
		line = strings.TrimRight(line, "\r")

		if m := codeFence.FindStringSubmatch(line); m != nil {
			switch {
			case fence == "":
				fence = m[1]
			case m[1][0] == fence[0] && len(m[1]) >= len(fence):
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}

		if m := atxHeading.FindStringSubmatch(line); m != nil {
			return plainText(m[1])
		}
	}
	return ""
}

func plainText(s string) string {
	s = wikiLinkText.ReplaceAllStringFunc(s, func(m string) string {
		parts := wikiLinkText.FindStringSubmatch(m)
		if parts[2] != "" {
			return parts[2]
		}
		return parts[1]
	})
	s = inlineLink.ReplaceAllString(s, "$1")
	s = emphasis.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}
