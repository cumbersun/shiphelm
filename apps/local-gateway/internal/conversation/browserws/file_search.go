package browserws

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"time"
)

type fileSearchEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
}

// Search metadata only, with the same excluded directories as the tree.
// Root confines traversal; symlink directories are never followed.
func searchWorkspaceFiles(ctx context.Context, root *os.Root, query string) ([]fileSearchEntry, bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows := []fileSearchEntry{}
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return rows, false
	}
	matchPath := strings.Contains(query, "/")
	partial, visited := false, 0
	_ = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil || visited >= 100000 {
			partial = true
			return fs.SkipAll
		}
		visited++
		if err != nil {
			partial = true
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		matchTarget := entry.Name()
		if matchPath {
			matchTarget = path
		}
		if !entry.Type().IsRegular() || !strings.Contains(strings.ToLower(matchTarget), query) {
			return nil
		}
		if len(rows) >= 500 {
			partial = true
			return fs.SkipAll
		}
		rows = append(rows, fileSearchEntry{Name: entry.Name(), Path: path, Type: "file"})
		return nil
	})
	return rows, partial
}
