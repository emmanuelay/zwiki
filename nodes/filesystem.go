package nodes

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/emmanuelay/zwiki/models"
	"github.com/emmanuelay/zwiki/pkg/md5"
	"gopkg.in/yaml.v2"
)

type Repository interface {
	GetAll(ctx context.Context) (models.Folder, error)
	GetNode(ctx context.Context, path string) (models.Node, error)
	GetNodeContent(path string) (string, error)
	CreateNode(ctx context.Context, path string, node models.Node) error
	UpdateNode(ctx context.Context, path string, node models.Node) error
	DeleteNode(ctx context.Context, path string, node models.Node) error
	RenameNode(ctx context.Context, oldPath, newPath string) error
	CreateFolder(ctx context.Context, path string) error
	DeleteFolder(ctx context.Context, path string) error
	RenameFolder(ctx context.Context, oldPath, newPath string) error
}

type fileSystemRepository struct {
	root string
}

func NewFileSystemRepository(root string) Repository {
	return &fileSystemRepository{
		root: root,
	}
}

func (repo *fileSystemRepository) GetAll(ctx context.Context) (models.Folder, error) {
	absoluteRoot, err := filepath.Abs(repo.root)
	if err != nil {
		return models.Folder{}, err
	}

	allNodes := []models.Node{}
	var dirs []string

	err = filepath.WalkDir(absoluteRoot, func(path string, d fs.DirEntry, err error) error {

		if strings.Contains(path, ".git/") || strings.Contains(path, ".vscode/") || strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if path != absoluteRoot {
				dirs = append(dirs, strings.ReplaceAll(path, absoluteRoot, ""))
			}
			return nil
		}

		if filepath.Ext(d.Name()) == ".md" {
			title := strings.TrimSuffix(filepath.Base(path), ".md")

			// Title: frontmatter title, else first "# heading", else filename
			var meta map[string]string
			if data, readErr := os.ReadFile(path); readErr == nil {
				if fields, body, parseErr := parseFrontmatter(data); parseErr == nil {
					meta = metaFromFields(fields)
					title = documentTitle(meta, body, title)
				}
			}

			node := models.Node{
				ID:    md5.Hash(path),
				Path:  strings.ReplaceAll(path, absoluteRoot, ""),
				Title: title,
				Slug:  models.Slug(strings.ReplaceAll(d.Name(), ".md", "")),
				Meta:  meta,
			}
			if fi, err := d.Info(); err == nil {
				node.ModTime = fi.ModTime().Unix()
			}

			allNodes = append(allNodes, node)
		}

		return nil
	})

	if err != nil {
		return models.Folder{}, err
	}

	// Augment list of nodes to tree
	root := models.Folder{
		ID:      "root",
		Folders: []models.Folder{},
		Nodes:   []models.Node{},
	}

	// Ensure all directories exist in the tree (including empty ones)
	for _, dir := range dirs {
		root.FindFolder(strings.Split(dir, string(os.PathSeparator)))
	}

	for idx := range allNodes {
		node := allNodes[idx]
		path := filepath.Dir(node.Path)
		folder := root.FindFolder(strings.Split(path, string(os.PathSeparator)))
		folder.Nodes = append(folder.Nodes, node)
	}

	sortFolder(&root)

	return root, nil
}

func sortFolder(f *models.Folder) {
	sort.Slice(f.Nodes, func(i, j int) bool {
		return naturalLess(treeLabel(f.Nodes[i]), treeLabel(f.Nodes[j]))
	})
	sort.Slice(f.Folders, func(i, j int) bool {
		return naturalLess(f.Folders[i].Name, f.Folders[j].Name)
	})
	for idx := range f.Folders {
		sortFolder(&f.Folders[idx])
	}
}

// treeLabel is how a document appears in the sidebar: its frontmatter title,
// else its filename. Unlike Title it doesn't fall back to the first heading,
// so the tree stays short and filename-ordered.
func treeLabel(n models.Node) string {
	if t := strings.TrimSpace(n.Meta["title"]); t != "" {
		return t
	}
	return strings.TrimSuffix(filepath.Base(n.Path), ".md")
}

func naturalLess(a, b string) bool {
	a = strings.ToLower(a)
	b = strings.ToLower(b)

	for len(a) > 0 && len(b) > 0 {
		aDigit := a[0] >= '0' && a[0] <= '9'
		bDigit := b[0] >= '0' && b[0] <= '9'

		if aDigit && bDigit {
			// Extract numeric parts
			aNum, aRest := extractNumber(a)
			bNum, bRest := extractNumber(b)
			if aNum != bNum {
				return aNum < bNum
			}
			a = aRest
			b = bRest
		} else if aDigit != bDigit {
			return aDigit
		} else {
			if a[0] != b[0] {
				return a[0] < b[0]
			}
			a = a[1:]
			b = b[1:]
		}
	}

	return len(a) < len(b)
}

func extractNumber(s string) (int, string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	n := 0
	for _, c := range s[:i] {
		n = n*10 + int(c-'0')
	}
	return n, s[i:]
}

func (repo *fileSystemRepository) GetNode(ctx context.Context, path string) (models.Node, error) {
	fullPath := filepath.Join(repo.root, path)
	absolutePath, err := filepath.Abs(fullPath)
	if err != nil {
		return models.Node{}, fmt.Errorf("failed building path: %w", err)
	}

	data, err := os.ReadFile(absolutePath)
	if err != nil {
		return models.Node{}, fmt.Errorf("failed reading file at '%v': %w", absolutePath, err)
	}

	fields, body, err := parseFrontmatter(data)
	if err != nil {
		return models.Node{}, fmt.Errorf("failed parsing frontmatter: %w", err)
	}

	meta := metaFromFields(fields)

	content := strings.TrimSpace(string(body))

	node := models.Node{
		ID:      absolutePath,
		Path:    "/" + strings.TrimPrefix(path, "/"),
		Title:   documentTitle(meta, body, strings.TrimSuffix(filepath.Base(path), ".md")),
		Content: content,
		Meta:    meta,
	}

	return node, nil
}

func (repo *fileSystemRepository) GetNodeContent(path string) (string, error) {
	fullPath := filepath.Join(repo.root, path)
	absolutePath, err := filepath.Abs(fullPath)
	if err != nil {
		return "", err
	}

	data, err := os.ReadFile(absolutePath)
	if err != nil {
		return "", err
	}

	_, body, err := parseFrontmatter(data)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(body)), nil
}

func (repo *fileSystemRepository) CreateNode(ctx context.Context, path string, node models.Node) error {
	fullPath := filepath.Join(repo.root, path)
	absolutePath, err := filepath.Abs(fullPath)
	if err != nil {
		return fmt.Errorf("failed building path: %w", err)
	}

	dir := filepath.Dir(absolutePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed creating directory: %w", err)
	}

	if _, err := os.Stat(absolutePath); err == nil {
		return fmt.Errorf("file already exists: %s", path)
	}

	// Start the note with a heading rather than a frontmatter title: the
	// heading is what the reader sees and edits, and documentTitle falls back
	// to it, so renaming the note is just a matter of editing that line.
	title := strings.TrimSuffix(filepath.Base(path), ".md")
	return os.WriteFile(absolutePath, []byte("# "+title+"\n"), 0644)
}

func (repo *fileSystemRepository) UpdateNode(ctx context.Context, path string, node models.Node) error {
	fullPath := filepath.Join(repo.root, path)
	absolutePath, err := filepath.Abs(fullPath)
	if err != nil {
		return fmt.Errorf("failed building path: %w", err)
	}

	// Start from the file's current frontmatter so list types, key order and
	// values the editor didn't touch survive the round trip.
	var original yaml.MapSlice
	if data, err := os.ReadFile(absolutePath); err == nil {
		if fields, _, err := parseFrontmatter(data); err == nil {
			original = fields
		}
	}

	out, err := renderDocument(mergeFrontmatter(original, node.Meta), node.Content)
	if err != nil {
		return err
	}

	return os.WriteFile(absolutePath, out, 0644)
}

func (repo *fileSystemRepository) DeleteNode(ctx context.Context, path string, node models.Node) error {
	fullPath := filepath.Join(repo.root, path)
	absolutePath, err := filepath.Abs(fullPath)
	if err != nil {
		return fmt.Errorf("failed building path: %w", err)
	}

	return os.Remove(absolutePath)
}

func (repo *fileSystemRepository) RenameNode(ctx context.Context, oldPath, newPath string) error {
	oldFull, err := filepath.Abs(filepath.Join(repo.root, oldPath))
	if err != nil {
		return fmt.Errorf("failed building old path: %w", err)
	}

	newFull, err := filepath.Abs(filepath.Join(repo.root, newPath))
	if err != nil {
		return fmt.Errorf("failed building new path: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(newFull), 0755); err != nil {
		return fmt.Errorf("failed creating directory: %w", err)
	}

	return os.Rename(oldFull, newFull)
}

func (repo *fileSystemRepository) CreateFolder(ctx context.Context, path string) error {
	fullPath, err := filepath.Abs(filepath.Join(repo.root, path))
	if err != nil {
		return fmt.Errorf("failed building path: %w", err)
	}

	return os.MkdirAll(fullPath, 0755)
}

func (repo *fileSystemRepository) DeleteFolder(ctx context.Context, path string) error {
	fullPath, err := filepath.Abs(filepath.Join(repo.root, path))
	if err != nil {
		return fmt.Errorf("failed building path: %w", err)
	}

	return os.RemoveAll(fullPath)
}

func (repo *fileSystemRepository) RenameFolder(ctx context.Context, oldPath, newPath string) error {
	oldFull, err := filepath.Abs(filepath.Join(repo.root, oldPath))
	if err != nil {
		return fmt.Errorf("failed building old path: %w", err)
	}

	newFull, err := filepath.Abs(filepath.Join(repo.root, newPath))
	if err != nil {
		return fmt.Errorf("failed building new path: %w", err)
	}

	return os.Rename(oldFull, newFull)
}
