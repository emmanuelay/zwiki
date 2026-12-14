package nodes

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/adrg/frontmatter"
	"gopkg.in/yaml.v2"
)

// The API and UI treat frontmatter as flat string values (models.Node.Meta).
// Lists, such as
//
//	tags:
//	  - Architecture
//	  - Authorization
//
// are exposed as one comma-separated string ("Architecture, Authorization"),
// which is the form the UI, search and /api/tags already split on.
// When writing back, the original YAML types and key order are preserved:
// a key that was a list stays a list, and unchanged values are kept as-is.

const listSeparator = ", "

// listKeys are written as YAML lists when they are new to a file.
var listKeys = map[string]bool{"tags": true}

// parseFrontmatter splits a document into its ordered frontmatter fields and body.
func parseFrontmatter(data []byte) (yaml.MapSlice, []byte, error) {
	var fields yaml.MapSlice
	body, err := frontmatter.Parse(bytes.NewReader(data), &fields)
	if err != nil {
		return nil, nil, err
	}
	return fields, body, nil
}

// metaFromFields flattens frontmatter fields into the string map used by the API.
func metaFromFields(fields yaml.MapSlice) map[string]string {
	meta := make(map[string]string, len(fields))
	for _, item := range fields {
		meta[fmt.Sprint(item.Key)] = metaString(item.Value)
	}
	return meta
}

// metaString renders a YAML value as a single string.
func metaString(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case []any:
		parts := make([]string, 0, len(val))
		for _, el := range val {
			if s := strings.TrimSpace(metaString(el)); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, listSeparator)
	case yaml.MapSlice:
		// Nested objects aren't editable in the UI; show them as inline YAML
		out, err := yaml.Marshal(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return strings.TrimSpace(string(out))
	default:
		return fmt.Sprint(val)
	}
}

// splitList turns "a, b, c" into ["a", "b", "c"], dropping empty entries.
func splitList(s string) []any {
	list := []any{}
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			list = append(list, part)
		}
	}
	return list
}

// mergeFrontmatter applies edited string values to the original fields.
// Keys keep their original order; new keys are appended alphabetically.
// Values that weren't changed keep their original YAML type (numbers, dates,
// nested objects); changed list values are written as lists again.
func mergeFrontmatter(original yaml.MapSlice, meta map[string]string) yaml.MapSlice {
	merged := make(yaml.MapSlice, 0, len(meta))
	seen := make(map[string]bool, len(meta))

	for _, item := range original {
		key := fmt.Sprint(item.Key)
		value, ok := meta[key]
		if !ok {
			continue // removed in the editor
		}
		seen[key] = true

		switch {
		case value == metaString(item.Value):
			merged = append(merged, item)
		case isList(item.Value):
			merged = append(merged, yaml.MapItem{Key: item.Key, Value: splitList(value)})
		default:
			merged = append(merged, yaml.MapItem{Key: item.Key, Value: value})
		}
	}

	var added []string
	for key := range meta {
		if !seen[key] {
			added = append(added, key)
		}
	}
	sort.Strings(added)
	for _, key := range added {
		if listKeys[key] {
			merged = append(merged, yaml.MapItem{Key: key, Value: splitList(meta[key])})
		} else {
			merged = append(merged, yaml.MapItem{Key: key, Value: meta[key]})
		}
	}

	return merged
}

func isList(v any) bool {
	_, ok := v.([]any)
	return ok
}

// renderDocument writes frontmatter (if any) followed by the body.
func renderDocument(fields yaml.MapSlice, content string) ([]byte, error) {
	var buf bytes.Buffer
	if len(fields) > 0 {
		out, err := yaml.Marshal(fields)
		if err != nil {
			return nil, fmt.Errorf("failed encoding frontmatter: %w", err)
		}
		buf.WriteString("---\n")
		buf.Write(out)
		buf.WriteString("---\n")
	}
	buf.WriteString(content)
	buf.WriteString("\n")
	return buf.Bytes(), nil
}
