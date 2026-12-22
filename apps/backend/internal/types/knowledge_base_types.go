package types

type KnowledgeBase struct {
	ID          string `json:"id"`
	SpaceID     string `json:"spaceId"`
	BusinessID  string `json:"businessId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RepoURL     string `json:"repoUrl"`
	Branch      string `json:"branch"`
	Provider    string `json:"provider"`
	HasToken    bool   `json:"hasToken"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type KnowledgeBasesResponse struct {
	List []KnowledgeBase `json:"list"`
}

type CreateKnowledgeBaseRequest struct {
	SpaceID     string `json:"spaceId"`
	BusinessID  string `json:"businessId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RepoURL     string `json:"repoUrl"`
	Branch      string `json:"branch"`
	Provider    string `json:"provider"`
	Token       string `json:"token"`
}

type PatchKnowledgeBaseRequest struct {
	SpaceID     *string `json:"spaceId,omitempty"`
	BusinessID  *string `json:"businessId,omitempty"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	RepoURL     *string `json:"repoUrl,omitempty"`
	Branch      *string `json:"branch,omitempty"`
	Provider    *string `json:"provider,omitempty"`
	Token       *string `json:"token,omitempty"`
}

type ProjectKnowledgeBaseResponse struct {
	KnowledgeBaseID string `json:"knowledgeBaseId"`
}

type PatchProjectKnowledgeBaseRequest struct {
	KnowledgeBaseID string `json:"knowledgeBaseId"`
}
