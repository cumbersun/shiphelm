package types

// Source: FEAT-b7c1-sub-business-lines.spec.md
// Trace: 1b2e992a-c026-47ea-92dc-5c58eef9475c

const (
	MaxChildrenPerBusiness = 50
)

// BusinessChild 子业务线响应结构。字段与 LifecycleBusiness 列表项一致，
// 但不再含 children/hasChildren（二级不可再有子级），也不冗余 parentId/parentName
// （父子关系由所在的嵌套位置自然表达）。
type BusinessChild struct {
	ID                    string               `json:"id"`
	SpaceID               string               `json:"spaceId"`
	SpaceName             string               `json:"spaceName"`
	Name                  string               `json:"name"`
	Description           string               `json:"description"`
	Status                string               `json:"status"`
	WikiID                string               `json:"wikiId,omitempty"`
	IterationMode         string               `json:"iterationMode"`
	CreatedBy             string               `json:"createdBy,omitempty"`
	CreatedByName         string               `json:"createdByName"`
	CreatedAt             int64                `json:"createdAt"`
	UpdatedAt             int64                `json:"updatedAt"`
	Modules               []BusinessModule     `json:"modules"`
	Repositories          []BusinessRepository `json:"repositories"`
	CanManageRepositories bool                 `json:"canManageRepositories"`
}
