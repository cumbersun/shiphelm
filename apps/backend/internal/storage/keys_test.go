package storage

import "testing"

func TestSkillVersionObjectKey(t *testing.T) {
	got := SkillVersionObjectKey("space-1", "skill-1", 2, "object-1", "package.zip")
	want := "space/space-1/skills/skill-1/versions/v2-object-1/package.zip"
	if got != want {
		t.Fatalf("SkillVersionObjectKey() = %q, want %q", got, want)
	}
}

func TestSkillVersionKeyObjectKey(t *testing.T) {
	got := SkillVersionKeyObjectKey("space-1", "demo-skill", 1, "../SKILL.md")
	want := "space/space-1/skills/demo-skill/versions/v1/SKILL.md"
	if got != want {
		t.Fatalf("SkillVersionKeyObjectKey() = %q, want %q", got, want)
	}
}

func TestDocumentVersionObjectKey(t *testing.T) {
	got := DocumentVersionObjectKey("space-1", "req-1", "doc-1", 3, "object-1", "content.md")
	want := "space/space-1/requirements/req-1/documents/doc-1/versions/v3-object-1/content.md"
	if got != want {
		t.Fatalf("DocumentVersionObjectKey() = %q, want %q", got, want)
	}
}

func TestCaseSetMarkdownObjectKey(t *testing.T) {
	got := CaseSetMarkdownObjectKey("space-1", "set-1", 2, "object-1", "content.md")
	want := "space/space-1/case-sets/set-1/markdown/v2-object-1/content.md"
	if got != want {
		t.Fatalf("CaseSetMarkdownObjectKey() = %q, want %q", got, want)
	}
	// 空间未知按 unknown 段落，且 setID 不得逃出目录。
	got = CaseSetMarkdownObjectKey("", "../x", 0, "o", "content.md")
	want = "space/unknown/case-sets/x/markdown/v1-o/content.md"
	if got != want {
		t.Fatalf("CaseSetMarkdownObjectKey(unknown) = %q, want %q", got, want)
	}
}

func TestObjectKeySanitizesFilename(t *testing.T) {
	got := SkillUploadRawObjectKey("space-1", "upload-1", "../SKILL.md")
	want := "space/space-1/skills/uploads/upload-1/raw/SKILL.md"
	if got != want {
		t.Fatalf("SkillUploadRawObjectKey() = %q, want %q", got, want)
	}
}

func TestSkillUploadDirectoryObjectKey(t *testing.T) {
	got := SkillUploadDirectoryObjectKey("space-1", "ray", "aa/SKILL.md")
	want := "space/space-1/skills/ray/aa/SKILL.md"
	if got != want {
		t.Fatalf("SkillUploadDirectoryObjectKey() = %q, want %q", got, want)
	}
}

func TestSkillUploadDirectoryObjectKeyTrimsRepeatedRoot(t *testing.T) {
	got := SkillUploadDirectoryObjectKey("space-1", "aa", "aa/SKILL.md")
	want := "space/space-1/skills/aa/SKILL.md"
	if got != want {
		t.Fatalf("SkillUploadDirectoryObjectKey() = %q, want %q", got, want)
	}
}

func TestSkillPackageObjectKey(t *testing.T) {
	got := SkillPackageObjectKey("space-1", "demo-skill")
	want := "space/space-1/skills/demo-skill.zip"
	if got != want {
		t.Fatalf("SkillPackageObjectKey() = %q, want %q", got, want)
	}
}
