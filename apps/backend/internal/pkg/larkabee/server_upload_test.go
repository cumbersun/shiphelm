package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServerClientUploadBatchesProviderFiveFileLimitWithoutLosingEvidence(t *testing.T) {
	for _, failure := range []string{"", "partial_second", "failed_second"} {
		t.Run(failure, func(t *testing.T) {
			counts := []int{}
			names := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/limen/api/v1/uploads" || r.Header.Get("X-Gate-User-Id") != "scoped-owner" || r.Header.Get("X-Limen-Token") != "platform-token" || r.Header.Get("X-Limen-Codrive-Token") != "delegated-token" {
					t.Error("upload scope changed")
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Error(err)
					return
				}
				files := r.MultipartForm.File["files"]
				counts = append(counts, len(files))
				if len(files) > 5 {
					http.Error(w, "at most 5", 422)
					return
				}
				out := []map[string]any{}
				for _, f := range files {
					names = append(names, f.Filename)
					out = append(out, map[string]any{"file_id": "id-" + f.Filename})
				}
				if len(counts) == 2 {
					if failure == "failed_second" {
						http.Error(w, "unavailable", 503)
						return
					}
					if failure == "partial_second" {
						out = nil
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"file_ids": out})
			}))
			defer server.Close()
			client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "assistant", LimenToken: "platform-token"}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			files := []UploadFile{}
			for i := 0; i < 6; i++ {
				files = append(files, UploadFile{Name: fmt.Sprintf("source-%d.csv", i), Data: []byte("same bytes may belong to different sources")})
			}
			got, err := client.UploadFiles(context.Background(), AskInput{UserID: "scoped-owner", SessionToken: "delegated-token"}, files)
			if failure != "" {
				if err == nil || len(got) != 0 {
					t.Fatalf("partial batch returned usable evidence: files=%d err=%v", len(got), err)
				}
				return
			}
			if err != nil || len(got) != 6 || len(counts) != 2 || counts[0] != 5 || counts[1] != 1 || len(names) != 6 {
				t.Fatalf("provider-sized batch lost evidence: counts=%v files=%d err=%v", counts, len(got), err)
			}
			for i, f := range got {
				if f["file_id"] != "id-"+files[i].Name {
					t.Fatal("upload/source ordering changed")
				}
			}
		})
	}
}
