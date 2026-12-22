package types

type ListMissionArtifactsQuery struct {
	ArtifactType string `form:"artifact_type,optional"`
}

// CreateMissionArtifactLinkRequest 人工挂链接物料，不接收 task_id。
type CreateMissionArtifactLinkRequest struct {
	ArtifactType string `json:"artifact_type"`
	Title        string `json:"title"`
	URL          string `json:"url"`
}
