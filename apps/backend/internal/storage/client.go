package storage

import "context"

type PutObjectInput struct {
	ContentDisposition string
	Key                string
	ContentType        string
	Body               []byte
}

type ObjectInfo struct {
	Provider string
	Bucket   string
	Key      string
	// Normalized physical storage scope; never part of an API payload.
	BasePath    string `json:"-"`
	ContentType string
	SizeBytes   int64
	Checksum    string
}

type ListedObject struct {
	Key       string
	SizeBytes int64
}

type Client interface {
	Put(ctx context.Context, input PutObjectInput) (ObjectInfo, error)
	Get(ctx context.Context, key string) ([]byte, error)
	List(ctx context.Context, prefix string) ([]ListedObject, error)
	SignURL(ctx context.Context, key string, ttlSeconds int) (string, error)
	// SignDownloadURL 生成携带响应覆盖参数的预签名 URL：对象存储按 contentDisposition
	// 与 contentType 返回 Content-Disposition / Content-Type，浏览器直连下载，后端不再代理转发。
	// RFC 6266/5987 的 disposition 构造由调用方负责（见 internal/pkg/tool）。
	SignDownloadURL(ctx context.Context, key string, ttlSeconds int, contentDisposition, contentType string) (string, error)
}
