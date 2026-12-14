// Package config reads a wiki's optional .zwiki.yml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/emmanuelay/zwiki/internal/vault"
	"gopkg.in/yaml.v2"
)

// FileName is looked for in the wiki's root folder.
const FileName = ".zwiki.yml"

// Config is a wiki's settings. Every field is optional.
//
//	title: VGR backend docs        # shown in the sidebar and browser tab
//	home: README.md                # note opened first
//	readOnly: false                # true: no editing, creating, moving or deleting
//	templates: document-templates  # folder whose notes are offered by "New note"
//	gitignore: true                # also hide what the root .gitignore hides
//	ignore:                        # .gitignore-style patterns to hide
//	  - likec4/**/*.json
//	  - drafts/
type Config struct {
	Title     string   `yaml:"title"`
	Home      string   `yaml:"home"`
	ReadOnly  bool     `yaml:"readOnly"`
	Templates string   `yaml:"templates"`
	Gitignore *bool    `yaml:"gitignore"`
	Ignore    []string `yaml:"ignore"`
}

// Load reads dir/.zwiki.yml. A missing file gives the defaults.
func Load(dir string) (Config, error) {
	var c Config
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.SetStrict(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return c, fmt.Errorf("%s: %w", FileName, err)
	}
	c.Home = strings.TrimPrefix(c.Home, "/")
	c.Templates = strings.Trim(c.Templates, "/")
	return c, nil
}

// UseGitignore is true unless the config turns it off.
func (c Config) UseGitignore() bool { return c.Gitignore == nil || *c.Gitignore }

// IgnoreRules builds the ignore rules for dir: the root .gitignore (if
// enabled) followed by the config's own patterns, which can override it.
func (c Config) IgnoreRules(dir string) *vault.Ignore {
	ig := vault.NewIgnore(nil)
	if c.UseGitignore() {
		if f, err := os.Open(filepath.Join(dir, ".gitignore")); err == nil {
			ig.AddFrom(f)
			f.Close()
		}
	}
	for _, p := range c.Ignore {
		ig.AddFrom(strings.NewReader(p))
	}
	return ig
}
