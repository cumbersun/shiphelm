package gitlab_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/gitlab"
)

func TestClient_TestConnection_OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/user" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("PRIVATE-TOKEN") != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "username": "testuser"})
	}))
	defer srv.Close()

	c := gitlab.NewClient(srv.URL, "test-token", 5)
	if err := c.TestConnection(context.Background()); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestClient_TestConnection_BadToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := gitlab.NewClient(srv.URL, "bad-token", 5)
	err := c.TestConnection(context.Background())
	if err == nil {
		t.Fatal("expected error for bad token, got nil")
	}
}

func TestClient_ListTree_OK(t *testing.T) {
	entries := []map[string]any{
		{"id": "abc", "name": "README.md", "type": "blob", "path": "README.md"},
		{"id": "def", "name": "product", "type": "tree", "path": "product"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(entries)
	}))
	defer srv.Close()

	c := gitlab.NewClient(srv.URL, "test-token", 5)
	tree, err := c.ListTree(context.Background(), "team/repo", "main")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(tree))
	}
	if tree[0].Path != "README.md" {
		t.Fatalf("unexpected first entry path: %s", tree[0].Path)
	}
}

func TestClient_GetFileContent_OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte("# Hello World"))
	}))
	defer srv.Close()

	c := gitlab.NewClient(srv.URL, "test-token", 5)
	content, err := c.GetFileContent(context.Background(), "team/repo", "README.md", "main")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if string(content) != "# Hello World" {
		t.Fatalf("unexpected content: %s", string(content))
	}
}

func TestClient_GetBranch_OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.EscapedPath() != "/api/v4/projects/team%2Frepo/repository/branches/feature%2Fdocs" {
			t.Fatalf("unexpected path: %s", r.URL.EscapedPath())
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"name": "feature/docs",
			"commit": map[string]any{
				"id":             "abcdef1234567890",
				"short_id":       "abcdef12",
				"committed_date": "2026-04-29T12:00:00.000+08:00",
				"title":          "update docs",
			},
		})
	}))
	defer srv.Close()

	c := gitlab.NewClient(srv.URL, "test-token", 5)
	branch, err := c.GetBranch(context.Background(), "team/repo", "feature/docs")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if branch.Commit.ShortID != "abcdef12" {
		t.Fatalf("short id = %q, want abcdef12", branch.Commit.ShortID)
	}
}
