package storage

import (
	"context"
	"net/url"
	"testing"
	"time"
)

// REQ-3560 S1-1：预签名 PUT 的请求构造必须与设计一致——方法、最终 Key（含 BasePath 前缀）、
// Content-Type / Content-Length 锁死、TTL 300 秒。Agent 拿到后原样 PUT，任何一项不符都会 403。
func TestS3ClientPresignPutBuildsSignedPutRequest(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "test-session")
	client, err := NewS3Client(S3Config{
		Provider: "s3",
		Bucket:   "bucket-a",
		Region:   "us-east-1",
		BasePath: "codrive",
	})
	if err != nil {
		t.Fatalf("NewS3Client() error = %v", err)
	}

	const rawKey = "artifacts/space-1/req-1/node-1/uploads/up-1/report.pdf"
	before := time.Now()
	prepared, err := client.PresignPut(context.Background(), PresignPutInput{
		Key:         rawKey,
		ContentType: "application/pdf",
		SizeBytes:   1048576,
		TTLSeconds:  300,
	})
	if err != nil {
		t.Fatalf("PresignPut() error = %v", err)
	}

	if prepared.Method != "PUT" {
		t.Fatalf("method = %q, want PUT", prepared.Method)
	}
	// Put() 走 withBasePath 而 SignURL() 不走，DB 里存的是加过前缀的 key。
	// PresignPut 必须回传最终 key，否则 complete 阶段按 DB 的 key 去 HEAD 会找不到对象。
	if want := "codrive/" + rawKey; prepared.Key != want {
		t.Fatalf("key = %q, want %q", prepared.Key, want)
	}
	if prepared.Bucket != "bucket-a" || prepared.Provider != "s3" {
		t.Fatalf("bucket/provider = %q/%q, want bucket-a/s3", prepared.Bucket, prepared.Provider)
	}
	if prepared.Headers["Content-Type"] != "application/pdf" {
		t.Fatalf("Content-Type header = %q, want application/pdf", prepared.Headers["Content-Type"])
	}
	if prepared.Headers["Content-Length"] != "1048576" {
		t.Fatalf("Content-Length header = %q, want 1048576", prepared.Headers["Content-Length"])
	}

	parsed, err := url.Parse(prepared.URL)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", prepared.URL, err)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		t.Fatalf("presigned URL is not externally reachable: %q", prepared.URL)
	}
	if got := parsed.Query().Get("X-Amz-Expires"); got != "300" {
		t.Fatalf("X-Amz-Expires = %q, want 300", got)
	}
	if got := parsed.Query().Get("X-Amz-Signature"); got == "" {
		t.Fatal("presigned URL carries no signature")
	}

	// TTL 是 300 秒（对 Linear MCP 的 60 秒有意放宽，见任务清单 2B.3）；
	// expires_at 必须自洽，Agent 靠它判断还能不能用。
	lower, upper := before.Add(295*time.Second), time.Now().Add(305*time.Second)
	if prepared.ExpiresAt.Before(lower) || prepared.ExpiresAt.After(upper) {
		t.Fatalf("expires_at = %v, want within [%v, %v]", prepared.ExpiresAt, lower, upper)
	}
}

// REQ-3560 S1-1：TTL 省略时回落到 300 秒，不产生永不过期的签名。
func TestS3ClientPresignPutDefaultsTTL(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	t.Setenv("AWS_SESSION_TOKEN", "test-session")
	client, err := NewS3Client(S3Config{
		Bucket: "bucket-a", Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("NewS3Client() error = %v", err)
	}
	prepared, err := client.PresignPut(context.Background(), PresignPutInput{
		Key: "artifacts/a/b/c/uploads/up-1/x.md", ContentType: "text/markdown", SizeBytes: 12,
	})
	if err != nil {
		t.Fatalf("PresignPut() error = %v", err)
	}
	parsed, err := url.Parse(prepared.URL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if got := parsed.Query().Get("X-Amz-Expires"); got != "300" {
		t.Fatalf("X-Amz-Expires = %q, want 300", got)
	}
}

// REQ-3560 S1-1：大小非法不得签出上传地址——签名会把 Content-Length 锁死，
// 签一个 0 字节或负数的上传请求没有任何合法用途。
func TestS3ClientPresignPutRejectsInvalidInput(t *testing.T) {
	client, err := NewS3Client(S3Config{
		Bucket: "bucket-a", Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("NewS3Client() error = %v", err)
	}
	cases := []struct {
		name  string
		input PresignPutInput
	}{
		{name: "empty key", input: PresignPutInput{Key: "", ContentType: "text/plain", SizeBytes: 1}},
		{name: "zero size", input: PresignPutInput{Key: "a/b.txt", ContentType: "text/plain", SizeBytes: 0}},
		{name: "negative size", input: PresignPutInput{Key: "a/b.txt", ContentType: "text/plain", SizeBytes: -1}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := client.PresignPut(context.Background(), testCase.input); err == nil {
				t.Fatal("PresignPut() error = nil, want error")
			}
		})
	}
}

// REQ-3560 S1-2 / T24：LocalClient 的签名地址是 local://，外部 Agent 无法访问，
// 因此它有意不实现 UploadPresigner——调用方据此返回 UPLOAD_TRANSPORT_UNSUPPORTED。
// 这条断言把"本地存储不能直传"钉成编译期以外的不变量，避免日后有人顺手补一个假实现。
func TestLocalClientIntentionallyDoesNotSupportPresignedUpload(t *testing.T) {
	var client Client = NewLocalClient(t.TempDir(), "bucket-a")
	if _, ok := client.(UploadPresigner); ok {
		t.Fatal("LocalClient must not implement UploadPresigner: local:// URLs are unreachable for external agents")
	}
}

// REQ-3560 S1-3：S3Client 仍然满足原有 storage.Client 契约，扩展能力走独立可选接口，
// 既有 8 个测试 fake 不受影响。
func TestS3ClientSatisfiesBothContracts(t *testing.T) {
	client, err := NewS3Client(S3Config{
		Bucket: "bucket-a", Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("NewS3Client() error = %v", err)
	}
	var _ Client = client
	var _ UploadPresigner = client
}
