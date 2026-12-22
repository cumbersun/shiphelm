package logic

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestRootSkillZipDirectory(t *testing.T) {
	dir := skillDirFromSkillPath("SKILL.md")
	if dir != "" {
		t.Fatalf("root directory = %q, want empty", dir)
	}
	body, err := zipSkillDirectory([]skillZipEntry{{Path: "SKILL.md", Body: []byte("# Review")}, {Path: "references/a.md", Body: []byte("reference")}}, dir)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 || archive.File[0].Name != "SKILL.md" || archive.File[1].Name != "references/a.md" {
		t.Fatalf("unexpected archive: %v", archive.File)
	}
}
