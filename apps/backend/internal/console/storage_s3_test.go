package console

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestGatewayS3HTTPContract(t *testing.T) {
	const actor = "aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa"
	seen := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.Method]++
		if r.URL.Path != "/packages" && r.URL.Path != "/packages/prod/codriver-gateway/install/a.zip" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		switch r.Method {
		case "HEAD":
			w.Header().Set("X-Amz-Meta-Version", "v1%2Brc")
			w.Header().Set("X-Amz-Meta-Operator-Id", actor)
			w.Header().Set("Content-Length", "3")
		case "PUT":
			if r.Header.Get("X-Amz-Meta-Version") != "v1%2Brc" || r.Header.Get("X-Amz-Meta-Operator-Id") != actor {
				t.Error("missing upload metadata")
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "zip" {
				t.Errorf("body %q", body)
			}
			want := "*"
			if seen["PUT"] == 2 {
				want = ""
			}
			if r.Header.Get("If-None-Match") != want {
				t.Errorf("condition: %q", r.Header.Get("If-None-Match"))
			}
		case "GET":
			if r.URL.Query().Get("list-type") == "2" {
				if r.URL.Query().Get("prefix") != "prod/codriver-gateway/" || r.URL.Query().Get("continuation-token") != "page2" {
					t.Errorf("query %v", r.URL.Query())
				}
				w.Header().Set("Content-Type", "application/xml")
				io.WriteString(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>page3</NextContinuationToken><Contents><Key>prod/codriver-gateway/install/a.zip</Key><Size>3</Size><LastModified>2026-11-23T00:00:00Z</LastModified></Contents><Contents><Key>prod/codriver-gateway/</Key></Contents><Contents><Key>prod/other/secret</Key></Contents></ListBucketResult>`)
			} else {
				w.Header().Set("Content-Length", "3")
				io.WriteString(w, "zip")
			}
		}
	}))
	defer server.Close()
	files := &gatewayS3{bucket: "packages", client: s3.NewFromConfig(aws.Config{Region: "test", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}, func(o *s3.Options) { o.BaseEndpoint = aws.String(server.URL); o.UsePathStyle = true })}
	ctx := context.Background()
	key := "prod/codriver-gateway/install/a.zip"
	for _, overwrite := range []bool{false, true} {
		if err := files.Put(ctx, key, strings.NewReader("zip"), 3, overwrite, UploadMetadata{Version: "v1+rc", OperatorID: actor}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := files.List(ctx, "prod/codriver-gateway/", "page2")
	if err != nil || len(list.Items) != 1 || list.NextToken != "page3" || list.Items[0].Size != 3 || list.Items[0].Version != "v1+rc" || list.Items[0].OperatorID != actor {
		t.Fatalf("%+v %v", list, err)
	}
	body, size, err := files.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, _ := io.ReadAll(body)
	if size != 3 || string(data) != "zip" {
		t.Fatal("download mismatch")
	}
	if err := files.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if seen["PUT"] != 2 || seen["GET"] != 2 || seen["DELETE"] != 1 {
		t.Fatal(seen)
	}
}
func TestGatewayStorageConfiguration(t *testing.T) {
	for _, c := range []config.ObjectStorageConf{{}, {Enabled: true, Bucket: "x"}, {Enabled: true, Bucket: "x", Region: "x", Provider: "local"}} {
		if _, _, err := NewGatewayFiles(context.Background(), c); err == nil {
			t.Fatal("accepted incomplete config")
		}
	}
}
func TestStorageOriginAndConflict(t *testing.T) {
	for _, tc := range []struct {
		origin, kind string
		status       int
	}{{"https://console.example.com", "application/octet-stream", 204}, {"https://evil.test", "application/octet-stream", 403}, {"", "application/octet-stream", 403}, {"https://console.example.com", "application/json", 415}} {
		r := httptest.NewRequest("PUT", "/api/console/storage/files", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.kind)
		w := httptest.NewRecorder()
		SameOriginFiles([]string{"https://console.example.com"})(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v got %d", tc, w.Code)
		}
	}
}
