package s3store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
)

type fakeS3 struct {
	body              []byte
	contentType       string
	omitContentLength bool
}

func (f fakeS3) GetObject(_ context.Context, _ *awss3.GetObjectInput, _ ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	size := int64(len(f.body))
	result := &awss3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(f.body)), ContentType: aws.String(f.contentType)}
	if !f.omitContentLength {
		result.ContentLength = &size
	}
	return result, nil
}

func TestDownloadValidatesChecksumAndCleansIsolatedFile(t *testing.T) {
	body := []byte("退款失败后进入补偿队列")
	sum := sha256.Sum256(body)
	downloader, err := newDownloader(fakeS3{body: body, contentType: "text/plain"}, Options{
		MaxFileBytes: 1024, TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := downloader.Download(context.Background(), ObjectRef{
		Bucket: "context", ObjectKey: "requirements/spec.txt", ExpectedSize: int64(len(body)),
		ExpectedChecksum: "sha256:" + hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	if file.ContentType != "text/plain" || file.SizeBytes != int64(len(body)) {
		t.Fatalf("downloaded file = %#v", file)
	}
	if _, err := os.Stat(file.Path); err != nil {
		t.Fatalf("temporary file is unavailable: %v", err)
	}
	path := file.Path
	if err := file.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temporary file still exists after cleanup: %v", err)
	}
	if err := file.Cleanup(); err != nil {
		t.Fatalf("Cleanup() must be idempotent: %v", err)
	}
}

func TestDownloadRejectsStreamingObjectOverLimit(t *testing.T) {
	downloader, err := newDownloader(fakeS3{body: bytes.Repeat([]byte("x"), 11), omitContentLength: true}, Options{
		MaxFileBytes: 10, TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = downloader.Download(context.Background(), ObjectRef{Bucket: "context", ObjectKey: "large.txt"})
	if !errors.Is(err, ErrObjectTooLarge) {
		t.Fatalf("Download() error = %v", err)
	}
}

func TestDownloadAllowsMetadataSizeMismatch(t *testing.T) {
	body := []byte("actual object content")
	downloader, err := newDownloader(fakeS3{body: body}, Options{
		MaxFileBytes: 1024, TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := downloader.Download(context.Background(), ObjectRef{
		Bucket: "context", ObjectKey: "stale-metadata.txt", ExpectedSize: 1,
	})
	if err != nil {
		t.Fatalf("Download() must use the downloaded object when metadata size is stale: %v", err)
	}
	defer file.Cleanup()
	if file.SizeBytes != int64(len(body)) {
		t.Fatalf("SizeBytes = %d, want actual downloaded size %d", file.SizeBytes, len(body))
	}
}

func TestDownloadRejectsChecksumMismatch(t *testing.T) {
	downloader, err := newDownloader(fakeS3{body: []byte("actual")}, Options{
		MaxFileBytes: 1024, TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = downloader.Download(context.Background(), ObjectRef{
		Bucket: "context", ObjectKey: "spec.txt",
		ExpectedChecksum: "sha256:" + hex.EncodeToString(make([]byte, sha256.Size)),
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("Download() error = %v", err)
	}
}
