package envconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEnv(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func unsetForTest(t *testing.T, key string) { t.Helper(); t.Setenv(key, ""); os.Unsetenv(key) }
func TestMalformedEnvFailsWithoutExposingCredentials(t *testing.T) {
	dir := t.TempDir()
	root := writeEnv(t, dir, "root.env", "ENV_TEST_ROOT=ready\n")
	bad := writeEnv(t, dir, "backend.env", "orphan-secret\n# 中文说明\nENV_TEST_BACKEND=value\n")
	unsetForTest(t, "ENV_TEST_ROOT")
	err := LoadOptional(root, bad)
	if err == nil {
		t.Fatal("malformed env silently accepted")
	}
	if !strings.Contains(err.Error(), bad) || strings.Contains(err.Error(), "orphan-secret") {
		t.Fatalf("unsafe/unhelpful error: %v", err)
	}
	if _, ok := os.LookupEnv("ENV_TEST_ROOT"); ok {
		t.Fatal("partial env loaded before validation")
	}
}
func TestOptionalMissingAndEnvironmentPrecedence(t *testing.T) {
	dir := t.TempDir()
	root := writeEnv(t, dir, "root.env", "ENV_TEST_SHARED=root\nENV_TEST_PROCESS=file\n")
	backend := writeEnv(t, dir, "backend.env", "ENV_TEST_SHARED=backend\nENV_TEST_BACKEND='kept value'\n")
	unsetForTest(t, "ENV_TEST_SHARED")
	unsetForTest(t, "ENV_TEST_BACKEND")
	t.Setenv("ENV_TEST_PROCESS", "process")
	if err := LoadOptional(filepath.Join(dir, "missing.env"), root, backend); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ENV_TEST_SHARED") != "root" || os.Getenv("ENV_TEST_BACKEND") != "kept value" || os.Getenv("ENV_TEST_PROCESS") != "process" {
		t.Fatal("precedence changed")
	}
}
func TestReadFailureIsNotIgnored(t *testing.T) {
	if err := LoadOptional(t.TempDir()); err == nil {
		t.Fatal("directory read error ignored")
	}
}
