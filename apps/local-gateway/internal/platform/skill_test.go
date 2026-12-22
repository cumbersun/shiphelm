package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSkillManagerInstallNormalizesUniqueSkillRoot(t *testing.T) {
	cases := map[string]string{
		"direct":       "SKILL.md",
		"single-root":  "architect/SKILL.md",
		"double-root":  "architect/architect/SKILL.md",
		"foreign-root": "bundle/architect/SKILL.md",
	}
	for name, skillPath := range cases {
		t.Run(name, func(t *testing.T) {
			baseDir := t.TempDir()
			manager := NewSkillManager(baseDir, nil)
			destDir := filepath.Join(baseDir, "architect")
			scriptPath := filepath.ToSlash(filepath.Join(filepath.Dir(skillPath), "scripts", "run.sh"))
			body := buildGatewaySkillZip(t, map[string]string{
				skillPath:  "---\nname: architect\ndescription: test\n---\nbody\n",
				scriptPath: "#!/bin/sh\n",
			})

			if err := manager.extractZip(body, destDir); err != nil {
				t.Fatalf("extractZip() error = %v", err)
			}
			for _, relative := range []string{"SKILL.md", "scripts/run.sh"} {
				if _, err := os.Stat(filepath.Join(destDir, relative)); err != nil {
					t.Fatalf("expected installed %s: %v", relative, err)
				}
			}
			if _, err := os.Stat(filepath.Join(destDir, "architect", "SKILL.md")); !os.IsNotExist(err) {
				t.Fatalf("duplicate nested skill root still exists, stat err = %v", err)
			}
		})
	}
}

func TestSkillManagerInstallRejectsMultipleSkillRoots(t *testing.T) {
	baseDir := t.TempDir()
	manager := NewSkillManager(baseDir, nil)
	destDir := filepath.Join(baseDir, "architect")
	body := buildGatewaySkillZip(t, map[string]string{
		"first/SKILL.md":  "first",
		"second/SKILL.md": "second",
	})

	if err := manager.extractZip(body, destDir); err == nil {
		t.Fatal("extractZip() expected multiple SKILL.md error")
	}
	if _, err := os.Stat(destDir); !os.IsNotExist(err) {
		t.Fatalf("invalid package should not leave installation directory, stat err = %v", err)
	}
}

func TestSkillManagerInvalidPackageKeepsExistingInstallation(t *testing.T) {
	baseDir := t.TempDir()
	manager := NewSkillManager(baseDir, nil)
	destDir := filepath.Join(baseDir, "architect")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := []byte("existing")
	if err := os.WriteFile(filepath.Join(destDir, "SKILL.md"), existing, 0o644); err != nil {
		t.Fatal(err)
	}
	invalidBody := buildGatewaySkillZip(t, map[string]string{"README.md": "missing skill"})

	if err := manager.extractZip(invalidBody, destDir); err == nil {
		t.Fatal("extractZip() expected missing SKILL.md error")
	}
	got, err := os.ReadFile(filepath.Join(destDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("existing installation was removed: %v", err)
	}
	if !bytes.Equal(got, existing) {
		t.Fatalf("existing SKILL.md = %q, want %q", got, existing)
	}
}

func TestSkillManagerIsInstalledRequiresRootSkillMarkdown(t *testing.T) {
	baseDir := t.TempDir()
	manager := NewSkillManager(baseDir, nil)
	destDir := filepath.Join(baseDir, "architect", "architect")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destDir, "SKILL.md"), []byte("body"), 0o644); err != nil {
		t.Fatal(err)
	}

	if manager.IsInstalled(context.Background(), &ComponentInfo{Key: "architect"}) {
		t.Fatal("nested SKILL.md must not count as a valid installation")
	}
}

func TestSkillManagerInstallKeepsExistingSkillWhenRemoteDownloadFails(t *testing.T) {
	baseDir := t.TempDir()
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client := server.Client()
	client.Timeout = time.Second
	manager := NewSkillManager(baseDir, client)
	destDir := filepath.Join(baseDir, "architect")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destDir, "SKILL.md"), []byte("local skill"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := manager.Install(context.Background(), &ComponentInfo{
		Key:         "architect",
		DownloadURL: server.URL + "/architect.zip",
		Checksum:    "remote-checksum",
	})
	if err != nil {
		t.Fatalf("Install() should keep the local skill on download failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "SKILL.md")); err != nil {
		t.Fatalf("local skill was removed: %v", err)
	}
}

func TestSkillManagerInstallSkipsRemoteDownloadForExistingSkillWithoutChecksum(t *testing.T) {
	baseDir := t.TempDir()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		http.NotFound(w, nil)
	}))
	defer server.Close()
	manager := NewSkillManager(baseDir, server.Client())
	destDir := filepath.Join(baseDir, "architect")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destDir, "SKILL.md"), []byte("local skill"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := manager.Install(context.Background(), &ComponentInfo{
		Key:         "architect",
		DownloadURL: server.URL + "/architect.zip",
		Checksum:    "remote-checksum",
	})
	if err != nil {
		t.Fatalf("Install() should reuse the local skill: %v", err)
	}
	if requests != 0 {
		t.Fatalf("expected no remote download, got %d request(s)", requests)
	}
}

func buildGatewaySkillZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %q: %v", name, err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}
