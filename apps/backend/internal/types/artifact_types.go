package types

type ArtifactsByWorkItemQuery struct {
	WorkItemId   string `form:"workItemId"`
	ArtifactType string `form:"artifactType,optional"`
}

type ArtifactData struct {
	ArtifactId   string `json:"artifact_id"`
	TaskId       string `json:"task_id,omitempty"`
	FileName     string `json:"file_name"`
	Format       string `json:"format"`
	MimeType     string `json:"mime_type"`
	Title        string `json:"title,omitempty"`
	SizeBytes    int64  `json:"size_bytes"`
	CreatedAt    int64  `json:"created_at,omitempty"`
	CreatedBy    string `json:"created_by,omitempty"`
	ArtifactType string `json:"artifact_type,omitempty"`
}

type ArtifactsListResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    []ArtifactData `json:"data"`
}

type ArtifactContentResp struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Data    ArtifactData `json:"data"`
}
