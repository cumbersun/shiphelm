package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/pkg/types"
)

func TestFSHandlerListResponseContract(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "example.txt"), []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(types.FSListRequest{Path: dir, Depth: 1, Sort: "name", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	(&FSHandler{}).HandleList(response, httptest.NewRequest(http.MethodPost, "/api/fs/ls", strings.NewReader(string(body))))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var result struct {
		Code int              `json:"code"`
		Data types.FSListData `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data.CWD != dir || result.Data.Count != 1 || len(result.Data.Children) != 1 {
		t.Fatalf("unexpected response: %+v", result)
	}
	entry := result.Data.Children[0]
	if entry.Name != "example.txt" || entry.Type != "file" || entry.Path != filepath.Join(dir, "example.txt") {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestFSHandlerRejectsMissingPath(t *testing.T) {
	response := httptest.NewRecorder()
	(&FSHandler{}).HandleList(response, httptest.NewRequest(http.MethodPost, "/api/fs/ls", strings.NewReader(`{}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
