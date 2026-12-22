package types

// AgentTemplateListRequest defines the allowlisted filters for published
// requirement templates exposed to Agent MCP.
type AgentTemplateListRequest struct {
	Keyword    *string `json:"keyword,omitempty"`
	TemplateID *string `json:"template_id,omitempty"`
	SpaceID    *string `json:"space_id,omitempty"`
}

type AgentTemplateListResponse struct {
	Total     int                     `json:"total"`
	Templates []AgentTemplateListItem `json:"templates"`
}

type AgentTemplateListItem struct {
	ID          string `json:"id"`
	TemplateKey string `json:"template_key"`
	Name        string `json:"name"`
	Version     int    `json:"version"`
	IsDefault   bool   `json:"is_default"`
}

// AgentSpaceListRequest defines the allowlisted filters for visible spaces.
type AgentSpaceListRequest struct {
	Keyword *string `json:"keyword,omitempty"`
	SpaceID *string `json:"space_id,omitempty"`
	Status  *string `json:"status,omitempty"`
}

type AgentSpaceListResponse struct {
	Total  int                  `json:"total"`
	Spaces []AgentSpaceListItem `json:"spaces"`
}

type AgentSpaceListItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// AgentBusinessListRequest defines the allowlisted filters for visible
// business lines. ParentBusinessID narrows the flat result to direct children.
type AgentBusinessListRequest struct {
	Keyword          *string `json:"keyword,omitempty"`
	BusinessID       *string `json:"business_id,omitempty"`
	SpaceID          *string `json:"space_id,omitempty"`
	ParentBusinessID *string `json:"parent_business_id,omitempty"`
	Status           *string `json:"status,omitempty"`
}

type AgentBusinessListResponse struct {
	Total      int                     `json:"total"`
	Businesses []AgentBusinessListItem `json:"businesses"`
}

type AgentBusinessListItem struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Status           string         `json:"status"`
	Space            AgentObjectRef `json:"space"`
	ParentBusinessID *string        `json:"parent_business_id"`
}
