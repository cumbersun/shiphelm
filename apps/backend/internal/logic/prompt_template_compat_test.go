package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoredPromptTemplateVersionsHaveSeparateContracts(t *testing.T) {
	oldContent, err := os.ReadFile(filepath.Join("..", "..", "db", "upsert_prompt_templates_0.4.0.sql"))
	if err != nil {
		t.Fatalf("read 0.4.0 template: %v", err)
	}
	oldTemplate := string(oldContent)
	if strings.Contains(oldTemplate, ".TaskSkills") {
		t.Fatal("0.4.0 template must not reference TaskSkills")
	}
	if !strings.Contains(oldTemplate, ".SkillKey") || !strings.Contains(oldTemplate, ".SkillName") {
		t.Fatal("0.4.0 template must retain the old gateway Skill contract")
	}

	legacyContent, err := os.ReadFile(filepath.Join("..", "..", "db", "upsert_prompt_templates_0.4.1.sql"))
	if err != nil {
		t.Fatalf("read 0.4.1 template migration: %v", err)
	}
	legacyTemplate := string(legacyContent)
	if !strings.Contains(legacyTemplate, "'0.4.1'") || !strings.Contains(legacyTemplate, ".SkillName") {
		t.Fatal("0.4.1 template migration must create the single-Skill contract")
	}

	newContent, err := os.ReadFile(filepath.Join("..", "..", "db", "upsert_prompt_templates_0.4.2.sql"))
	if err != nil {
		t.Fatalf("read 0.4.2 template migration: %v", err)
	}
	newTemplate := string(newContent)
	if !strings.Contains(newTemplate, "'0.4.2'") || !strings.Contains(newTemplate, ".TaskSkills") {
		t.Fatal("0.4.2 template migration must create the multi-Skill contract")
	}
}

func TestPromptVersionComparisonSupportsGatewayVersions(t *testing.T) {
	oldVersion, ok := parsePromptTemplateVersion("0.4.1")
	if !ok {
		t.Fatal("parse old gateway version")
	}
	newVersion, ok := parsePromptTemplateVersion("0.4.2")
	if !ok {
		t.Fatal("parse new gateway version")
	}
	if comparePromptVersions(oldVersion, newVersion) >= 0 {
		t.Fatal("0.4.1 must sort before 0.4.2")
	}
}
