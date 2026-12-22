package storage

import (
	"context"
	"errors"
	"time"
)

// defaultPresignTTLSeconds 是上传/下载签名地址的默认有效期。
//
// Linear MCP 给 Agent 的签名地址只有 60 秒，我们放宽到 300 秒是因为容量前提不同：
// Linear 附件多为几百 KB 的截图，而 Codrive Artifact 上限 100 MiB，60 秒内传完需要
// 约 14 Mbps 上行，不现实。放宽的补偿是对象 Key 只由后端生成、签名锁死 Content-Type
// 与 Content-Length、每用户未过期 DRAFT 有固定上限。
const defaultPresignTTLSeconds = 300

// ErrObjectNotFound 表示对象存储里不存在该对象。调用方据此区分"Agent 还没 PUT"
// （UPLOAD_NOT_FOUND）与"对象存储本身不可用"（BACKEND_UNAVAILABLE）。
var ErrObjectNotFound = errors.New("object not found in object storage")

// PresignPutInput 描述一次直传申请。Key 由后端生成，绝不接受调用方提交的任意 Key。
type PresignPutInput struct {
	Key         string
	ContentType string
	SizeBytes   int64
	TTLSeconds  int
}

// PreparedUpload 是交给 Agent 原样执行的上传请求。Headers 必须逐条回传，漏一条就会 403。
type PreparedUpload struct {
	Method    string
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
	Provider  string
	Bucket    string
	// Key 是加过 BasePath 前缀的最终对象 Key，必须落库；complete 阶段按它 HEAD 对象。
	Key string
}

// ObjectStat 是 HEAD 对象的结果，用于 complete 阶段校验 Agent 实际传上来的内容。
type ObjectStat struct {
	ContentType string
	SizeBytes   int64
	// Checksum 形如 "sha256:<hex>"；仅当对象带校验和元数据时才有值，否则为空串。
	Checksum string
}

// UploadPresigner 是 Client 之外的可选能力，与仓库既有的 QualityArtifactWriteRepository、
// projectMaterialDownloader 同一惯例：新增能力单开接口，既有的 8 个 storage.Client
// 测试 fake 保持源码兼容，不被无关改动波及。
//
// LocalClient 有意不实现本接口——它只能给出 local:// 地址，外部 Agent 访问不到。
// 调用方对断言失败的情况返回 UPLOAD_TRANSPORT_UNSUPPORTED（设计 §12、T24）。
type UploadPresigner interface {
	PresignPut(ctx context.Context, input PresignPutInput) (PreparedUpload, error)
	StatObject(ctx context.Context, key string) (ObjectStat, error)
}

func normalizePresignTTL(ttlSeconds int) int {
	if ttlSeconds <= 0 {
		return defaultPresignTTLSeconds
	}
	return ttlSeconds
}
