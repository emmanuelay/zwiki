# zwiki

**A zettelkasten-style wiki for any folder of markdown.**

A small wiki for a folder of markdown files. Point it at any folder (project docs, a notes vault) and browse, search and edit it in the browser. Files stay plain markdown on disk: edit them in zwiki, in your editor, or with git, and zwiki follows along.

## Features

- **Sidebar tree** of folders and notes, natural sort ("ADR 2" before "ADR 10"), full keyboard navigation (Tab, arrows, Enter)
- **Rendering** on the server: GitHub-flavoured markdown (tables, task lists, footnotes), syntax highlighting, Mermaid diagrams drawn in Go
- **Links**: `[[wiki-links]]` by title, file name or path, relative `.md` links, `#heading` anchors; broken links are marked and listed
- **Backlinks**: every note shows which notes link to it
- **Search** (`⌘K`): whole words and prefixes, titles ranked first, filter by tag
- **Tags** from frontmatter, with a tag view and suggestions while tagging
- **Editor** (CodeMirror) with markdown highlighting, search and a frontmatter form; saving keeps your YAML's types and key order
- **Link assistance** while writing: type `[[` to pick a note and get a relative markdown link, `#` for its headings; missing notes and headings are underlined, ⌘-click follows a link
- **Renames keep links working**: moving or renaming a note or folder rewrites the relative links it would break, in other notes and in the moved notes themselves
- **Safe saves**: atomic writes, and a warning instead of overwriting when the file changed on disk since you opened it
- **Live**: changes on disk show up immediately; the page reloads itself when zwiki is restarted
- **Templates** for new notes, **read-only mode**, **static HTML export**
- **Offline**: no CDNs; everything is in the single binary

## Install

```sh
brew trust emmanuelay/tap
brew install emmanuelay/tap/zwiki
```

Homebrew only installs from taps you've marked as trusted; the first line does that once. Update later with `brew upgrade zwiki`.

Or download a binary for macOS, Linux or Windows from [Releases](https://github.com/emmanuelay/zwiki/releases).

From source:

```sh
make install          # builds ./zwiki and symlinks it into ~/.local/bin
```

Make sure `~/.local/bin` is on your `PATH`. Rebuilding (`make build`) updates the installed command, since it's a symlink. `make uninstall` removes it.

## Use

```sh
zwiki                       # serve the current folder on http://localhost:1337
zwiki ~/notes               # serve another folder
zwiki -open ~/notes         # ...and open it in the browser
zwiki -read-only docs       # browse only: no editing, creating, moving or deleting
zwiki export -out site docs # write docs as a static HTML site to ./site
zwiki version
```

| Flag         | Default     | Description |
|--------------|-------------|-------------|
| `-port`      | `1337`      | Port. If the default is taken, the next free one is used, so several wikis can run at once |
| `-host`      | `127.0.0.1` | Address to listen on. `0.0.0.0` shares the wiki on your network: anyone who can reach it can read **and edit** it, so combine it with `-read-only` |
| `-open`      | off         | Open the browser |
| `-read-only` | off         | Disable all changes |
| `-verbose`   | off         | Log every API request (changes and errors are always logged) |
| `-path`      | `.`         | The folder, for scripts that used it; same as the argument |

`zwiki export` takes `-out` (default `zwiki-site`, must be empty or new). The site works from any web server or straight from disk.

### Keyboard

| Keys        | |
|-------------|-|
| `⌘K`        | Search |
| `⌘E`        | Edit / back to viewing (won't throw away unsaved edits) |
| `⌘S`        | Save |
| `⌥⌘N`       | New note next to the current one |
| `⌘\`        | Show or hide the outline |
| Tab, arrows | Move through the sidebar; Enter opens, ← → close and open folders |

In the editor:

| Keys | |
|------|-|
| `[[` | Link to a note: suggests notes by title, file name or path, and inserts `[Title](../folder/note.md)`. Picking “Create …” makes the note next to this one |
| `](` | Suggests notes for the link you're writing, and fills in empty link text |
| `#` in a link | Suggests that note's headings (`](#` for this note's) |
| ⌘-click | Follow the link under the pointer |
| `⌘F` | Find and replace |
| Ctrl-Space | Show suggestions |

On Windows and Linux, use Ctrl for ⌘.

## Notes

A note is any `.md` file. Its **title** is the frontmatter `title`, else its first `# heading`, else its file name. New notes start with a `# heading`, so renaming one is just editing that line. The sidebar shows file names (or a frontmatter `title`) to stay compact; hover to see the full title.

```markdown
---
tags:
  - architecture
  - adr
status: accepted
---
# ADR 12: Choice of database

See [[ADR 11]], [the overview](../arkitektur/oversikt.md#databas) and [[Ordlista#API]].

![](img/schema.svg)
```

- **Links**: zwiki writes relative markdown links, which also work on GitHub and in any editor. When you rename or move a note or folder, links that would break are rewritten: links to it from other notes, and relative links (including images) inside the moved notes. Nothing else in the files changes. Wiki-links are matched by name and aren't rewritten.
- **Wiki-links** `[[name]]` find a note by path (`[[adr/adr-12]]`), title or file name, ignoring case. `[[name|label]]` changes the text, `[[name#heading]]` jumps to a heading, `![[image.png]]` embeds an image. Clicking a link to a missing note offers to create it.
- **Relative links and images** resolve from the note's folder, as on GitHub. Root-relative paths (`/assets/x.svg`) start at the wiki folder.
- **Tags** can be a YAML list or a comma-separated string; zwiki keeps whichever you use.
- **Mermaid**: fenced ` ```mermaid ` blocks become diagrams (flowcharts, sequence, class, state, ER, and more). If a diagram can't be drawn, its source is shown with the reason.
- Raw HTML in notes is allowed but sanitised: no scripts, event handlers or `javascript:` links.

## Settings: `.zwiki.yml`

Optional, in the wiki's root folder. Unknown keys are reported, so typos don't pass silently.

```yaml
title: VGR backend docs        # sidebar and browser tab
home: README.md                # the note opened first
readOnly: false                # same as -read-only
templates: document-templates  # "New note" offers the notes in this folder
gitignore: true                # also hide what the root .gitignore hides (default true)
ignore:                        # more .gitignore-style patterns to hide
  - likec4/**/*.json
  - drafts/
  - "!drafts/keep.md"
```

Hidden files and folders (`.git`, `.env`, …) and `node_modules` are always ignored: they're not listed, served, searched or editable.

**Templates** are ordinary notes. In a template, `{{title}}` becomes the new note's name and `{{date}}` today's date (YYYY-MM-DD). If the template has no `# heading`, one with the note's name is added.

## Security

zwiki edits files, so it's careful about who can reach it:

- It listens on `127.0.0.1` and only answers requests addressed to `localhost`, which defeats DNS-rebinding tricks.
- Changes must come from zwiki's own page: requests from other websites are refused, and JSON bodies are required.
- All file access goes through Go's `os.Root`, so no path (`..`, symlinks) can reach outside the wiki folder. The wiki root itself can't be deleted.
- Rendered notes are sanitised, and the page's Content Security Policy only runs zwiki's own scripts. Files served from the wiki (SVGs, HTML attachments) are sandboxed and can't run scripts against zwiki.

## API

JSON over HTTP; paths are wiki paths with a leading slash.

| Method & path | |
|---|---|
| `GET /api/config` | Title, home note, read-only flag |
| `GET /api/tree` | Folder tree with titles, labels and tags |
| `GET /api/notes/{path}` | A note: `title`, `meta`, `tags`, `content` (markdown), `html`, `headings`, `backlinks`, `version` |
| `PUT /api/notes/{path}` | Save `{content, meta, version}`. `409` with `code: "conflict"` if the file changed since `version` (send an empty version to overwrite) |
| `POST /api/notes` | Create `{path, template?}`; `409` with `code: "exists"` if it's there |
| `DELETE /api/notes/{path}` | Delete a note |
| `POST /api/move` | Rename or move a note or folder `{from, to}`; never overwrites. Returns `{path, updated}`: the new path and the notes whose links were rewritten |
| `POST /api/folders`, `DELETE /api/folders/{path}` | Create or delete a folder |
| `GET /api/search?q=` | Results with highlighted fragments, and tag facets |
| `GET /api/tags`, `GET /api/templates`, `GET /api/links/broken` | Tags with counts, template notes, broken links |
| `POST /api/diagram?theme=light\|dark` | Mermaid source in, SVG out (`422` with the reason if invalid) |
| `GET /api/events` | Server-sent events: `hello`, `tree-changed`, `assets-changed` |

Errors are `{"error": "...", "code": "..."}` with a fitting status.

## How it's built

```
cmd/zwiki          command line: serve and export, graceful shutdown
internal/vault     the only file access: os.Root, ignore rules, atomic writes
internal/note      parsing notes: frontmatter, titles, tags, templates (no I/O)
internal/render    markdown to safe HTML (goldmark + bluemonday), links, headings, Mermaid
internal/catalog   every note in memory: tree, tags, link resolution, backlinks
internal/search    full-text index (bleve, in memory)
internal/wiki      the application: reading, saving, creating, moving; change events
internal/watch     file watcher (fsnotify): changes on disk -> wiki.Sync
internal/server    HTTP API, events, security checks, the UI
internal/export    static site
web/               the UI: plain ES modules, no build step
```

The catalog is the single source of truth for listings. The file watcher calls `wiki.Sync`, which re-reads only files whose size or modification time changed, updates search, and tells open pages what changed. zwiki's own writes update the catalog immediately.

The UI in `web/js` is split by concern (`viewer`, `editor`, `markdown-editor`, `linking`, `tree`, `search`, `live`, `tags`, `actions`, `keys`, …); `app.js` wires them together. highlight.js and a CodeMirror bundle are vendored in `web/vendor`; `make vendor-codemirror` rebuilds the bundle from `tools/codemirror` (needs npm).

## Develop

```sh
make run       # build and serve the example wiki in ./tests
make develop   # rebuild and restart on changes (needs air); open pages reload themselves
make test      # all tests, with the race detector
make lint      # go vet
make export    # export ./tests to ./zwiki-site
```

UI files are embedded in the binary, so rebuild after changing them (`make develop` does).
