package types

// AgentArtifactUploadPrepareRequest 只携带文件元数据，绝不携带文件内容——
// 文件字节走对象存储数据面，不穿过 MCP 与 Backend 的 JSON 控制面。
type AgentArtifactTarget struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type AgentArtifactUploadPrepareRequest struct {
	FileName       string `json:"file_name"`
	ContentType    string `json:"content_type,omitempty"`
	SizeBytes      int64  `json:"size_bytes"`
	ArtifactType   string `json:"artifact_type,omitempty"`
	Title          string `json:"title,omitempty"`
	ChecksumSHA256 string `json:"checksum_sha256,omitempty"`
}

// AgentArtifactUploadRequestSpec 是交给 Agent 原样执行的 HTTP 请求描述。
// Headers 必须逐条回传，漏一条就会被对象存储以 403 拒绝。
type AgentArtifactUploadRequestSpec struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

type AgentArtifactUploadPrepareResponse struct {
	Target              *AgentArtifactTarget           `json:"target,omitempty"`
	Destination         string                         `json:"destination,omitempty"`
	SupportedOperations []string                       `json:"supported_operations,omitempty"`
	UploadID            string                         `json:"upload_id"`
	ExpiresAt           string                         `json:"expires_at"`
	UploadRequest       AgentArtifactUploadRequestSpec `json:"upload_request"`
}

type AgentArtifactUploadCompleteResponse struct {
	Target          *AgentArtifactTarget `json:"target,omitempty"`
	ArtifactID      string               `json:"artifact_id"`
	StorageObjectID string               `json:"storage_object_id"`
	WorkItemID      string               `json:"work_item_id"`
	ArtifactType    string               `json:"artifact_type"`
	FileName        string               `json:"file_name"`
	Format          string               `json:"format"`
	ContentType     string               `json:"content_type"`
	SizeBytes       int64                `json:"size_bytes"`
	ChecksumSHA256  string               `json:"checksum_sha256,omitempty"`
}
