package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestArtifactCleanupScopeMatchesPhysicalS3Key(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "test-session")
	const logical = "artifacts/unknown/missions/attempt/file.md"
	for _, tc := range []struct{ base, wantBase, wantKey string }{
		{"", "", logical}, {"/uploads/test/", "uploads/test", "uploads/test/" + logical},
		{"file", "", logical}, {"artifacts", "artifacts", logical},
		{"artifacts/unknown", "artifacts/unknown", logical}, {"uploads/artifacts", "uploads/artifacts", "uploads/artifacts/" + logical},
	} {
		t.Run(tc.base, func(t *testing.T) {
			var mu sync.Mutex
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				mu.Lock()
				paths = append(paths, r.Method+" "+r.URL.Path)
				mu.Unlock()
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer server.Close()
			client, err := NewS3Client(S3Config{Bucket: "cleanup-test", Region: "local-test", Endpoint: server.URL, BasePath: tc.base})
			if err != nil {
				t.Fatal(err)
			}
			object, err := client.Put(context.Background(), PutObjectInput{Key: logical, Body: []byte("proof"), ContentType: "text/markdown"})
			if err != nil {
				t.Fatal(err)
			}
			bucket, scope := client.ArtifactCleanupScope()
			if bucket != "cleanup-test" || object.Bucket != bucket || scope != tc.wantBase || object.BasePath != tc.wantBase || object.Key != tc.wantKey {
				t.Fatalf("scope mismatch: %+v %s %s", object, bucket, scope)
			}
			if err := client.Delete(context.Background(), object.Key); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(paths) != 2 || paths[0] != "PUT /cleanup-test/"+object.Key || paths[1] != "DELETE /cleanup-test/"+object.Key {
				t.Fatalf("physical key changed: %+v %s", paths, object.Key)
			}
			raw, err := json.Marshal(object)
			if err != nil || strings.Contains(string(raw), "BasePath") {
				t.Fatalf("internal storage scope serialized: %s %v", raw, err)
			}
		})
	}
}

func TestLocalArtifactCleanupScope(t *testing.T) {
	client := NewLocalClient(t.TempDir(), "local-bucket")
	object, err := client.Put(context.Background(), PutObjectInput{Key: "artifacts/local/proof.md", Body: []byte("proof")})
	if err != nil {
		t.Fatal(err)
	}
	bucket, base := client.ArtifactCleanupScope()
	if bucket != object.Bucket || base != "" || object.BasePath != "" {
		t.Fatalf("local scope %s %s %+v", bucket, base, object)
	}
	if err := client.Delete(context.Background(), object.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(context.Background(), object.Key); err == nil {
		t.Fatal("local bytes remain")
	}
}
