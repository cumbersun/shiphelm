package types

type Tag struct {
	ID      string `json:"id"`
	SpaceID string `json:"spaceId"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Kind    string `json:"kind"`
}

type ListTagsQuery struct {
	SpaceID  string `form:"spaceId"`
	Keyword  string `form:"keyword,optional"`
	Kind     string `form:"kind,optional"`
	Page     int    `form:"page,optional"`
	PageSize int    `form:"pageSize,optional"`
}

type ListTagsResponse struct {
	List     []Tag `json:"list"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	Total    int64 `json:"total"`
}

type CreateTagRequest struct {
	SpaceID string `json:"spaceId"`
	Name    string `json:"name"`
	Kind    string `json:"kind,omitempty"`
}

type PatchTagRequest struct {
	Name *string `json:"name,omitempty"`
	Kind *string `json:"kind,omitempty"`
}

type DeleteTagResponse struct {
	ID string `json:"id"`
}

type PutRequirementTagsRequest struct {
	Names []string `json:"names"`
}

type PutBugTagsRequest struct {
	Names   []string `json:"names"`
	SpaceID string   `json:"spaceId"`
}

type RequirementTagsResponse struct {
	Tags []Tag `json:"tags"`
}

type PutProjectTagsRequest struct {
	Names []string `json:"names"`
}

type ProjectTagsResponse struct {
	Tags []Tag `json:"tags"`
}
