package nexus_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestClient_ImportWikiMaterialPreservesExplicitScope(t *testing.T) {
	for _, kind := range []string{"queued", "succeeded", "wrong_scope", "missing_scope", "missing_job"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "POST" || r.URL.Path != "/v1/integration/material-import-jobs" {
					t.Errorf("unexpected import route %s", r.URL.Path)
					return
				}
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("invalid body")
					return
				}
				if body["wikiId"] != "wiki-1" || body["scopeType"] != "wiki" || body["scopeId"] != "wiki-1" || body["workspaceId"] != nil || body["spaceId"] != nil || body["title"] != nil {
					t.Errorf("import silently changed scope or empty defaults: %#v", body)
					return
				}
				for _, key := range []string{"permissionBindings", "tags", "links", "originals"} {
					if !reflect.DeepEqual(body[key], []any{}) {
						t.Errorf("%s must be a real empty array", key)
					}
				}
				job := map[string]any{"id": "job-1", "wikiId": "wiki-1", "scopeType": "wiki", "scopeId": "wiki-1", "status": kind}
				switch kind {
				case "wrong_scope":
					job["scopeId"] = "another-wiki"
				case "missing_scope":
					delete(job, "wikiId")
					delete(job, "scopeType")
					delete(job, "scopeId")
				case "missing_job":
					delete(job, "id")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(202)
				json.NewEncoder(w).Encode(map[string]any{"job": job})
			}))
			defer srv.Close()
			c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIPrefix: "/v1", WorkspaceID: "must-not-be-used"})
			resp, err := c.ImportWikiMaterial(context.Background(), "wiki-1", nexus.CreateMaterialImportJobRequest{SourceURL: "https://example.org", IdempotencyKey: "operation-1"})
			if strings.HasPrefix(kind, "wrong_") || strings.HasPrefix(kind, "missing_") {
				if err == nil {
					t.Fatal("unverified receipt accepted")
				}
			} else {
				if err != nil || resp.WikiID != "wiki-1" || resp.Items[0].Status != kind || kind == "queued" && resp.Succeeded != 0 {
					t.Fatalf("invalid async receipt %#v %v", resp, err)
				}
			}
			if calls != 1 {
				t.Fatal("unexpected submission count")
			}
			_, err = c.ImportWikiMaterial(context.Background(), "wiki-1", nexus.CreateMaterialImportJobRequest{WorkspaceID: "workspace-conflict", IdempotencyKey: "conflict"})
			if err == nil || calls != 1 {
				t.Fatal("ambiguous scope reached remote")
			}
		})
	}
}

func TestClient_ImportWikiMaterialFileUsesVerifiedUploadSession(t *testing.T) {
	for _, wrongInit := range []bool{false, true} {
		t.Run(map[bool]string{false: "matching", true: "foreign_session"}[wrongInit], func(t *testing.T) {
			content := []byte("hello-wiki")
			sum := sha256.Sum256(content)
			hash := hex.EncodeToString(sum[:])
			var uploaded []byte
			parts, imports := 0, 0
			session := func(status string) map[string]any {
				return map[string]any{"uploadSessionId": "session-1", "wikiId": "wiki-1", "scopeType": "wiki", "scopeId": "wiki-1", "status": status, "contentHash": hash, "size": len(content), "partSize": 4, "blobRef": "upload:session-1"}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == "POST" && r.URL.Path == "/v1/integration/uploads/init":
					var in map[string]any
					json.NewDecoder(r.Body).Decode(&in)
					if in["scopeType"] != "wiki" || in["scopeId"] != "wiki-1" || in["workspaceId"] != nil || in["contentHash"] != hash {
						t.Error("file upload changed scope/content")
					}
					out := session("pending")
					if wrongInit {
						out["scopeId"] = "foreign-wiki"
					}
					json.NewEncoder(w).Encode(out)
				case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/v1/integration/uploads/session-1/parts/"):
					var in map[string]string
					json.NewDecoder(r.Body).Decode(&in)
					raw, e := base64.StdEncoding.DecodeString(in["contentBase64"])
					if e != nil {
						t.Error(e)
					}
					partHash := sha256.Sum256(raw)
					if r.Header.Get("x-part-hash") != hex.EncodeToString(partHash[:]) {
						t.Error("part checksum missing")
					}
					uploaded = append(uploaded, raw...)
					parts++
					w.WriteHeader(204)
				case r.Method == "POST" && r.URL.Path == "/v1/integration/uploads/session-1/complete":
					json.NewEncoder(w).Encode(session("completed"))
				case r.Method == "POST" && r.URL.Path == "/v1/integration/material-import-jobs":
					var in nexus.CreateMaterialImportJobRequest
					json.NewDecoder(r.Body).Decode(&in)
					imports++
					if in.WikiID != "wiki-1" || in.ScopeType != "wiki" || in.ScopeID != "wiki-1" || in.WorkspaceID != "" || in.SourceType != "file" || len(in.Originals) != 1 || in.Originals[0].BlobRef != "upload:session-1" || in.ContentHash != hash {
						t.Error("job is not bound to confirmed original")
					}
					json.NewEncoder(w).Encode(map[string]any{"job": map[string]any{"id": "job-file", "wikiId": "wiki-1", "scopeType": "wiki", "scopeId": "wiki-1", "status": "queued"}})
				default:
					t.Errorf("unexpected endpoint %s %s", r.Method, r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer srv.Close()
			c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIPrefix: "/v1", WorkspaceID: "do-not-use"})
			resp, err := c.ImportWikiMaterialFile(context.Background(), "wiki-1", nexus.CreateMaterialImportJobRequest{IdempotencyKey: "file-op-1"}, "source.txt", "text/plain", content)
			if wrongInit {
				if err == nil || parts != 0 || imports != 0 {
					t.Fatal("foreign session received file bytes or job")
				}
				return
			}
			if err != nil || resp.Items[0].Status != "queued" || imports != 1 || parts != 3 || string(uploaded) != string(content) {
				t.Fatalf("file upload/import did not reconcile: %v", err)
			}
		})
	}
}
