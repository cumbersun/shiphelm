package browserws

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSearchWorkspaceFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"deep/unopened/README.md", "other.txt", "node_modules/hidden.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("body"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "README.md"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "README.md"), filepath.Join(dir, "README-link.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, query := range []string{"readme", "DEEP/UNOPENED"} {
		rows, partial := searchWorkspaceFiles(context.Background(), root, query)
		if partial || len(rows) != 1 || rows[0].Path != "deep/unopened/README.md" {
			t.Fatalf("%s: %+v partial=%v", query, rows, partial)
		}
	}
	rows, _ := searchWorkspaceFiles(context.Background(), root, "hidden")
	if len(rows) != 0 {
		t.Fatal(rows)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, partial := searchWorkspaceFiles(ctx, root, "readme")
	if !partial {
		t.Fatal("cancelled scan must be marked incomplete")
	}
}

func TestSearchWorkspaceFilesResultLimit(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 501; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("match-%03d.txt", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	rows, partial := searchWorkspaceFiles(context.Background(), root, "match")
	if len(rows) != 500 || !partial {
		t.Fatalf("rows=%d partial=%v", len(rows), partial)
	}
	rows, partial = searchWorkspaceFiles(context.Background(), root, "   ")
	if len(rows) != 0 || partial {
		t.Fatal("empty search should not scan")
	}
}

func TestSearchWorkspaceFilesMatchesNameUnlessQueryContainsSlash(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"skills/docs/SKILL.md", "skills/docs/agents/openai.yaml", "skills/docs/assets/icon.png", "other/skill-notes.txt"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"SKILL", []string{"other/skill-notes.txt", "skills/docs/SKILL.md"}},
		{"SKILL.md", []string{"skills/docs/SKILL.md"}},
		{"docs", nil},
		{"DOCS/AGENTS", []string{"skills/docs/agents/openai.yaml"}},
		{"docs/SKILL", []string{"skills/docs/SKILL.md"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			rows, partial := searchWorkspaceFiles(context.Background(), root, tc.query)
			if partial || len(rows) != len(tc.want) {
				t.Fatalf("query=%s rows=%+v partial=%v", tc.query, rows, partial)
			}
			for i, row := range rows {
				if row.Path != tc.want[i] {
					t.Fatalf("got %s want %s", row.Path, tc.want[i])
				}
			}
		})
	}
}
