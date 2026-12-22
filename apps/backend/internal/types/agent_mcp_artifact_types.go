package types

type AgentArtifactContent struct {
	Encoding string `json:"encoding"`
	Text     string `json:"text"`
}

type AgentArtifactDownload struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}

type AgentArtifactGetResponse struct {
	Version        string                 `json:"version,omitempty"`
	ArtifactID     string                 `json:"artifact_id"`
	ArtifactNo     string                 `json:"artifact_no,omitempty"`
	ArtifactKind   string                 `json:"artifact_kind"`
	ArtifactType   string                 `json:"artifact_type"`
	WorkItemID     string                 `json:"work_item_id,omitempty"`
	WorkItemNo     string                 `json:"work_item_no,omitempty"`
	Title          string                 `json:"title,omitempty"`
	FileName       string                 `json:"file_name,omitempty"`
	Format         string                 `json:"format,omitempty"`
	ContentType    string                 `json:"content_type,omitempty"`
	SizeBytes      int64                  `json:"size_bytes,omitempty"`
	ChecksumSHA256 string                 `json:"checksum_sha256,omitempty"`
	Content        *AgentArtifactContent  `json:"content,omitempty"`
	Download       *AgentArtifactDownload `json:"download,omitempty"`
	SourceURL      string                 `json:"source_url,omitempty"`
	CreatedBy      string                 `json:"created_by,omitempty"`
	CreatedAt      string                 `json:"created_at"`
}
