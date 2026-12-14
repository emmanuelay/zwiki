package render

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"time"

	mermaid "github.com/zkrebbekx/go-mermaid"
)

// Mermaid diagrams are rendered server-side to SVG with go-mermaid (pure Go,
// no browser or Node). The UI posts the source of each ```mermaid block and
// shows the result in an <img>, so no script in an SVG can ever run.

const (
	MaxDiagramSource = 256 << 10 // 256 KiB of Mermaid source is plenty
	diagramTimeout   = 10 * time.Second
	diagramCacheSize = 256
)

// Palettes follow the macOS-style tokens in web/css/theme.css.
var diagramThemes = map[string]mermaid.Palette{
	"zwiki-light": {
		Background: "#ffffff",
		NodeFill:   "#f5f5f7", // --bg-sidebar
		NodeStroke: "#c7c7cc", // systemGray3
		Text:       "#1d1d1f", // label
		Edge:       "#8e8e93", // systemGray
	},
	"zwiki-dark": {
		Background: "#1e1e1e",
		NodeFill:   "#2c2c2e", // systemGray5 (dark)
		NodeStroke: "#545458", // separator (opaque)
		Text:       "#f5f5f7",
		Edge:       "#8e8e93",
	},
}

const diagramFont = "-apple-system, BlinkMacSystemFont, system-ui, sans-serif"

type diagramCache struct {
	mu      sync.Mutex
	entries map[[32]byte][]byte
}

var renderedDiagrams = &diagramCache{entries: make(map[[32]byte][]byte)}

func (c *diagramCache) get(key [32]byte) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	svg, ok := c.entries[key]
	return svg, ok
}

func (c *diagramCache) put(key [32]byte, svg []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= diagramCacheSize {
		c.entries = make(map[[32]byte][]byte) // simple reset; diagrams are cheap to re-render
	}
	c.entries[key] = svg
}

// Diagram renders Mermaid source to SVG in the light or dark palette.
// Errors are returned as-is so the UI can show what's wrong with the diagram.
func Diagram(source string, dark bool) ([]byte, error) {
	themeName := "zwiki-light"
	if dark {
		themeName = "zwiki-dark"
	}
	palette := diagramThemes[themeName]

	key := sha256.Sum256([]byte(themeName + "\x00" + source))
	if svg, ok := renderedDiagrams.get(key); ok {
		return svg, nil
	}

	type result struct {
		svg []byte
		err error
	}
	done := make(chan result, 1)

	// go-mermaid is pre-1.0: guard against panics and runaway layouts.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- result{err: fmt.Errorf("diagram renderer crashed: %v", r)}
			}
		}()
		svg, err := mermaid.Render(source,
			mermaid.WithCustomTheme(themeName, palette),
			mermaid.WithTransparentBackground(),
			mermaid.WithFont(diagramFont, 14),
			mermaid.WithPadding(16),
		)
		done <- result{svg: svg, err: err}
	}()

	select {
	case res := <-done:
		if res.err != nil {
			return nil, res.err
		}
		renderedDiagrams.put(key, res.svg)
		return res.svg, nil
	case <-time.After(diagramTimeout):
		return nil, errors.New("diagram took too long to render")
	}
}
