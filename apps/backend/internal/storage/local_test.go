package storage

import (
	"context"
	"net/url"
	"os"
	"testing"
)

func TestLocalClientPutGetAndSignURL(t *testing.T) {
	root := t.TempDir()
	client := NewLocalClient(root, "bucket-a")

	obj, err := client.Put(context.Background(), PutObjectInput{
		Key:         "space/space-1/documents/doc-1/content.md",
		ContentType: "text/markdown",
		Body:        []byte("hello object"),
	})
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if obj.Bucket != "bucket-a" {
		t.Fatalf("bucket = %q, want bucket-a", obj.Bucket)
	}
	if obj.SizeBytes != int64(len("hello object")) {
		t.Fatalf("size = %d, want %d", obj.SizeBytes, len("hello object"))
	}
	if obj.Checksum == "" {
		t.Fatal("checksum is empty")
	}

	body, err := client.Get(context.Background(), obj.Key)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if string(body) != "hello object" {
		t.Fatalf("Get() = %q, want hello object", string(body))
	}

	signedURL, err := client.SignURL(context.Background(), obj.Key, 300)
	if err != nil {
		t.Fatalf("SignURL() error = %v", err)
	}
	if signedURL == "" {
		t.Fatal("signed url is empty")
	}
	if _, err := os.Stat(root + "/space/space-1/documents/doc-1/content.md"); err != nil {
		t.Fatalf("object file not written: %v", err)
	}
}

func TestLocalClientSignDownloadURLIncludesResponseOverrides(t *testing.T) {
	client := NewLocalClient(t.TempDir(), "bucket-a")
	signedURL, err := client.SignDownloadURL(context.Background(), "space/file.txt", 120, `attachment; filename="file.txt"`, "text/plain")
	if err != nil {
		t.Fatalf("SignDownloadURL() error = %v", err)
	}
	parsed, err := url.Parse(signedURL)
	if err != nil {
		t.Fatalf("parse signed URL: %v", err)
	}
	query := parsed.Query()
	if parsed.Scheme != "local" || parsed.Host != "bucket-a" || parsed.Path != "/space/file.txt" {
		t.Fatalf("signed URL = %q", signedURL)
	}
	if query.Get("ttl") != "120" {
		t.Fatalf("ttl query = %q, want 120", query.Get("ttl"))
	}
	if query.Get("content_disposition") != `attachment; filename="file.txt"` {
		t.Fatalf("content_disposition = %q", query.Get("content_disposition"))
	}
	if query.Get("content_type") != "text/plain" {
		t.Fatalf("content_type = %q", query.Get("content_type"))
	}
}

func TestCOSEndpointFromRegion(t *testing.T) {
	got := COSEndpointFromRegion("ap-guangzhou")
	want := "https://cos.ap-guangzhou.myqcloud.com"
	if got != want {
		t.Fatalf("COSEndpointFromRegion() = %q, want %q", got, want)
	}
}
