package types

// Source: docs/specs/FEAT-7A1C-requirement-artifact-link.spec.md.

const (
	ArtifactKindFile = "FILE"
	ArtifactKindLink = "LINK"
)

type CreateRequirementArtifactLinkRequest struct {
	NodeID       string `json:"node_id,optional,omitempty"`
	WorkItemID   string `json:"work_item_id,optional,omitempty"`
	ArtifactType string `json:"artifact_type"`
	Title        string `json:"title,optional,omitempty"`
	URL          string `json:"url"`
}
