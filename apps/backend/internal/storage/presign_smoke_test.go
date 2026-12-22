package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// REQ-3560 T25：对真实 S3 兼容对象存储的冒烟。
//
// 单元测试只能证明预签名请求的**构造**正确；对象存储会不会接受这个签名、Agent 所在网络
// 能不能访问到端点，只有真的打一次才知道。未跑通本测试之前，不得声称上传链路生产可用。
//
// 默认跳过。在已配置 IAM 角色的容器内运行，凭证由 AWS SDK 默认链获取：
//
//	CODRIVE_S3_SMOKE=1 \
//	CODRIVE_S3_BUCKET=... CODRIVE_S3_REGION=... CODRIVE_S3_ENDPOINT=... \
//	go test ./internal/storage/ -run TestPresignedUploadRoundTripAgainstRealObjectStorage -v
//
// 测试自己清理写入的对象；对象 Key 带 _smoke 段，便于事后辨认与批量清理。
func TestPresignedUploadRoundTripAgainstRealObjectStorage(t *testing.T) {
	if strings.TrimSpace(os.Getenv("CODRIVE_S3_SMOKE")) != "1" {
		t.Skip("real object storage smoke is opt-in: set CODRIVE_S3_SMOKE=1 in an IAM-enabled environment")
	}
	client, err := NewS3Client(S3Config{
		Provider: "s3",
		Bucket:   mustSmokeEnv(t, "CODRIVE_S3_BUCKET"),
		Region:   mustSmokeEnv(t, "CODRIVE_S3_REGION"),
		Endpoint: os.Getenv("CODRIVE_S3_ENDPOINT"),
		BasePath: os.Getenv("CODRIVE_S3_BASE_PATH"),
	})
	if err != nil {
		t.Fatalf("NewS3Client() error = %v", err)
	}

	ctx := context.Background()
	body := []byte("REQ-3560 presigned upload smoke\n" + time.Now().UTC().Format(time.RFC3339Nano) + "\n")
	sum := sha256.Sum256(body)
	uploadID := uuid.NewString()
	rawKey := fmt.Sprintf("artifacts/_smoke/req-3560/node-smoke/uploads/%s/smoke.txt", uploadID)

	prepared, err := client.PresignPut(ctx, PresignPutInput{
		Key:         rawKey,
		ContentType: "text/plain",
		SizeBytes:   int64(len(body)),
		TTLSeconds:  300,
	})
	if err != nil {
		t.Fatalf("PresignPut() error = %v", err)
	}
	t.Cleanup(func() {
		if err := client.Delete(ctx, prepared.Key); err != nil {
			t.Logf("cleanup: delete %s failed: %v", prepared.Key, err)
		}
	})
	t.Logf("presigned PUT prepared: method=%s key=%s url=%s",
		prepared.Method, prepared.Key, redactSignedURL(prepared.URL))

	// ---- 1. 按工具说明原样执行 PUT：真实对象存储必须接受这个签名 ----
	status, respBody := doSmokeRequest(t, prepared.Method, prepared.URL, prepared.Headers, body)
	if status < 200 || status >= 300 {
		t.Fatalf("real PUT rejected the presigned request: status=%d body=%s", status, truncateSmoke(respBody))
	}

	// ---- 2. HEAD：complete 阶段据此确认"Agent 真的传上来了"，并核对大小与类型 ----
	stat, err := client.StatObject(ctx, prepared.Key)
	if err != nil {
		t.Fatalf("StatObject() after upload error = %v", err)
	}
	if stat.SizeBytes != int64(len(body)) {
		t.Fatalf("HEAD size = %d, want %d", stat.SizeBytes, len(body))
	}
	if !strings.HasPrefix(stat.ContentType, "text/plain") {
		t.Fatalf("HEAD content type = %q, want text/plain", stat.ContentType)
	}

	// ---- 3. 下载：artifact.get 的 download 模式必须真的能取回同样的字节 ----
	downloadURL, err := client.SignDownloadURL(ctx, prepared.Key, 300,
		`attachment; filename="smoke.txt"`, "text/plain")
	if err != nil {
		t.Fatalf("SignDownloadURL() error = %v", err)
	}
	getStatus, downloaded := doSmokeRequest(t, http.MethodGet, downloadURL, nil, nil)
	if getStatus != http.StatusOK {
		t.Fatalf("signed download failed: status=%d body=%s", getStatus, truncateSmoke(downloaded))
	}
	if !bytes.Equal(downloaded, body) {
		t.Fatalf("downloaded %d bytes, want the %d bytes that were uploaded", len(downloaded), len(body))
	}
	if got := hex.EncodeToString(sum[:]); got == "" {
		t.Fatal("unreachable: checksum computation failed")
	}

	// ---- 4. HEAD 一个从未上传过的 Key：必须映射成 ErrObjectNotFound ----
	// complete 靠这条区分"Agent 还没 PUT"（UPLOAD_NOT_FOUND，可重试）
	// 与"对象存储挂了"（BACKEND_UNAVAILABLE，别重试）。
	missingKey := fmt.Sprintf("artifacts/_smoke/req-3560/node-smoke/uploads/%s/never-uploaded.txt", uuid.NewString())
	if _, err := client.StatObject(ctx, missingKey); err == nil {
		t.Fatal("StatObject() on a missing object returned no error")
	} else if !strings.Contains(err.Error(), ErrObjectNotFound.Error()) {
		t.Fatalf("StatObject() on a missing object error = %v, want ErrObjectNotFound", err)
	}
}

// REQ-3560 T25 反向验证：工具说明里"必须原样回传全部 headers""大小被锁死"两句话
// 不是文案，是真实约束。这里用真实对象存储把它们证出来——否则模型漏发 header 时
// 我们无法解释失败原因，用户也会以为是我们的 bug。
func TestPresignedUploadRejectsTamperedRequestsAgainstRealObjectStorage(t *testing.T) {
	if strings.TrimSpace(os.Getenv("CODRIVE_S3_SMOKE")) != "1" {
		t.Skip("real object storage smoke is opt-in: set CODRIVE_S3_SMOKE=1 in an IAM-enabled environment")
	}
	client, err := NewS3Client(S3Config{
		Provider: "s3",
		Bucket:   mustSmokeEnv(t, "CODRIVE_S3_BUCKET"),
		Region:   mustSmokeEnv(t, "CODRIVE_S3_REGION"),
		Endpoint: os.Getenv("CODRIVE_S3_ENDPOINT"),
		BasePath: os.Getenv("CODRIVE_S3_BASE_PATH"),
	})
	if err != nil {
		t.Fatalf("NewS3Client() error = %v", err)
	}
	ctx := context.Background()
	body := []byte("REQ-3560 tamper check\n")

	newPrepared := func(t *testing.T) PreparedUpload {
		t.Helper()
		uploadID := uuid.NewString()
		prepared, err := client.PresignPut(ctx, PresignPutInput{
			Key:         fmt.Sprintf("artifacts/_smoke/req-3560/node-smoke/uploads/%s/tamper.txt", uploadID),
			ContentType: "text/plain",
			SizeBytes:   int64(len(body)),
			TTLSeconds:  300,
		})
		if err != nil {
			t.Fatalf("PresignPut() error = %v", err)
		}
		t.Cleanup(func() { _ = client.Delete(ctx, prepared.Key) })
		return prepared
	}

	t.Run("dropping a signed header is rejected", func(t *testing.T) {
		prepared := newPrepared(t)
		headers := map[string]string{}
		for name, value := range prepared.Headers {
			if name == "Content-Type" {
				continue // 刻意漏掉一个被签名覆盖的 header
			}
			headers[name] = value
		}
		status, respBody := doSmokeRequest(t, prepared.Method, prepared.URL, headers, body)
		if status >= 200 && status < 300 {
			t.Fatalf("object storage accepted a PUT missing a signed header (status=%d)", status)
		}
		t.Logf("dropping Content-Type correctly rejected: status=%d body=%s", status, truncateSmoke(respBody))
	})

	t.Run("changing the declared content type is rejected", func(t *testing.T) {
		prepared := newPrepared(t)
		headers := map[string]string{}
		for name, value := range prepared.Headers {
			headers[name] = value
		}
		headers["Content-Type"] = "application/pdf"
		status, respBody := doSmokeRequest(t, prepared.Method, prepared.URL, headers, body)
		if status >= 200 && status < 300 {
			t.Fatalf("object storage accepted a PUT with a different Content-Type (status=%d)", status)
		}
		t.Logf("content-type swap correctly rejected: status=%d body=%s", status, truncateSmoke(respBody))
	})

	// content-length 确实在 X-Amz-SignedHeaders 里（实测："content-length;content-type;host"），
	// 所以真正的篡改必须同时放大声明值与实际字节——只放大 body 而保持声明值不变的话，
	// Go 会按 ContentLength 截断，S3 收到的仍是完全合规的请求，测不出任何东西。
	// 第一版就是这么写的，差点得出"S3 接受超量上传"的错误结论。
	t.Run("declaring and sending a different number of bytes is rejected", func(t *testing.T) {
		prepared := newPrepared(t)
		longer := append(append([]byte{}, body...), []byte("extra bytes beyond the declaration")...)
		headers := map[string]string{}
		for name, value := range prepared.Headers {
			headers[name] = value
		}
		headers["Content-Length"] = strconv.Itoa(len(longer))
		status, respBody := doSmokeRequest(t, prepared.Method, prepared.URL, headers, longer)
		if status >= 200 && status < 300 {
			// 真到了这一步，说明"签名锁死大小"是我们的一厢情愿，complete 的 HEAD 校验
			// 就成了唯一防线——那必须把这条写进已知限制，而不是继续宣称签名锁了大小。
			t.Fatalf("object storage accepted a body larger than the prepared declaration (status=%d)", status)
		}
		t.Logf("oversized declaration correctly rejected: status=%d body=%s", status, truncateSmoke(respBody))
	})

	// 真实世界的失败形态：Agent 用对了 URL，但实际发出的字节数与 prepare 时声明的不一致。
	// 这里不手动设 Content-Length，让 HTTP 客户端按真实 body 长度填——于是请求里的
	// content-length 与签名覆盖的值不符，对象存储直接拒。
	//
	// 顺带钉住一个容易误判的事实：如果显式把 Content-Length 设成声明值却发更长的 body，
	// Go 的 http.Client 会在本地就报 "ContentLength=N with Body length M" 而根本不发出去。
	// 那种失败**不是**"S3 接受了超量上传"，别照着它下结论。
	t.Run("sending more bytes than declared is rejected", func(t *testing.T) {
		prepared := newPrepared(t)
		longer := append(append([]byte{}, body...), []byte("extra bytes beyond the declaration")...)
		headers := map[string]string{}
		for name, value := range prepared.Headers {
			if strings.EqualFold(name, "Content-Length") {
				continue // 交给 http.Client 按真实长度填，模拟 Agent 传错字节数
			}
			headers[name] = value
		}
		status, respBody := doSmokeRequest(t, prepared.Method, prepared.URL, headers, longer)
		if status >= 200 && status < 300 {
			t.Fatalf("object storage accepted %d bytes for a %d-byte declaration (status=%d)",
				len(longer), len(body), status)
		}
		t.Logf("byte-count mismatch correctly rejected: status=%d body=%s", status, truncateSmoke(respBody))
		// 既然被拒，对象就不该存在——complete 随后会以 UPLOAD_NOT_FOUND 收场。
		if _, err := client.StatObject(ctx, prepared.Key); err == nil {
			t.Fatal("rejected upload must not leave an object behind")
		}
	})
}

func mustSmokeEnv(t *testing.T, name string) string {
	t.Helper()
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		t.Fatalf("%s is required for the object storage smoke test", name)
	}
	return value
}

func doSmokeRequest(
	t *testing.T, method, rawURL string, headers map[string]string, body []byte,
) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequest(method, rawURL, reader)
	if err != nil {
		t.Fatalf("build %s request: %v", method, err)
	}
	for name, value := range headers {
		if strings.EqualFold(name, "Content-Length") {
			// Go 的 http.Request 用 ContentLength 字段而不是 header 发送这一项。
			if parsed, convErr := strconv.ParseInt(value, 10, 64); convErr == nil {
				request.ContentLength = parsed
			}
			continue
		}
		request.Header.Set(name, value)
	}
	if body != nil && request.ContentLength == 0 {
		request.ContentLength = int64(len(body))
	}
	response, err := (&http.Client{Timeout: 60 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("%s request failed: %v", method, err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, payload
}

// redactSignedURL 只保留可定位的部分，抹掉签名与凭据——签名 URL 是临时 bearer secret，
// 不得进日志（设计 §13.4、§16.1）。测试日志同样算日志。
func redactSignedURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "[UNPARSEABLE URL]"
	}
	query := parsed.Query()
	for name := range query {
		lowered := strings.ToLower(name)
		if strings.Contains(lowered, "signature") || strings.Contains(lowered, "credential") ||
			strings.Contains(lowered, "token") {
			query.Set(name, "[REDACTED]")
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func truncateSmoke(payload []byte) string {
	text := strings.TrimSpace(string(payload))
	if len(text) > 400 {
		return text[:400] + "…"
	}
	return text
}
