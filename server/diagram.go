package server

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	mermaid "github.com/zkrebbekx/go-mermaid"
)

// Mermaid diagrams are rendered server-side to SVG with go-mermaid (pure Go,
// no browser or Node). The UI posts the source of each ```mermaid block and
// shows the result in an <img>, so no script in an SVG can ever run.

const (
	maxDiagramSource = 256 << 10 // 256 KiB of Mermaid source is plenty
	diagramTimeout   = 10 * time.Second
	diagramCacheSize = 256
)

// Palettes follow the macOS-style tokens in public/css/theme.css.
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

// RenderDiagram renders Mermaid source to SVG.
// Errors are returned as-is so the UI can show what's wrong with the diagram.
func RenderDiagram(source, themeName string) ([]byte, error) {
	palette, ok := diagramThemes[themeName]
	if !ok {
		themeName = "zwiki-light"
		palette = diagramThemes[themeName]
	}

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

// RenderDiagramHandler: POST /api/diagram?theme=light|dark with the Mermaid
// source as the request body. Returns image/svg+xml, or 422 with the error text.
func (a *Api) RenderDiagramHandler(w http.ResponseWriter, r *http.Request) {
	source, err := io.ReadAll(io.LimitReader(r.Body, maxDiagramSource+1))
	if err != nil {
		http.Error(w, "failed reading diagram source", http.StatusBadRequest)
		return
	}
	if len(source) > maxDiagramSource {
		http.Error(w, "diagram source is too large", http.StatusRequestEntityTooLarge)
		return
	}

	themeName := "zwiki-light"
	if r.URL.Query().Get("theme") == "dark" {
		themeName = "zwiki-dark"
	}

	svg, err := RenderDiagram(string(source), themeName)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		io.WriteString(w, err.Error())
		return
	}

	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(svg)
}
