package types

import "time"

type GlobalSearchResult struct {
	Type            string  `json:"type"`
	TargetID        string  `json:"targetId"`
	Title           string  `json:"title"`
	Subtitle        string  `json:"subtitle,omitempty"`
	Number          string  `json:"number,omitempty"`
	SpaceID         string  `json:"spaceId,omitempty"`
	SpaceName       string  `json:"spaceName,omitempty"`
	ProjectID       string  `json:"projectId,omitempty"`
	ProjectName     string  `json:"projectName,omitempty"`
	RequirementID   string  `json:"requirementId,omitempty"`
	RequirementName string  `json:"requirementName,omitempty"`
	CardID          string  `json:"cardId,omitempty"`
	Entity          string  `json:"entity,omitempty"`
	Status          string  `json:"status,omitempty"`
	StatusLabel     string  `json:"statusLabel,omitempty"`
	Priority        string  `json:"priority,omitempty"`
	PriorityLabel   string  `json:"priorityLabel,omitempty"`
	PersonID        string  `json:"personId,omitempty"`
	PersonName      string  `json:"personName,omitempty"`
	UpdatedAt       int64   `json:"updatedAt,omitempty"`
	Score           float64 `json:"score"`
}

type GlobalSearchFilter struct {
	Statuses   []string `json:"statuses,omitempty"`
	Priorities []string `json:"priorities,omitempty"`
	PersonID   string   `json:"personId,omitempty"`
}

type GlobalSearchRequest struct {
	Query          string
	CurrentSpaceID string
	TargetType     string
	Filter         GlobalSearchFilter
}

type GlobalSearchFacetOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type GlobalSearchFacets struct {
	Statuses   []GlobalSearchFacetOption `json:"statuses,omitempty"`
	Priorities []GlobalSearchFacetOption `json:"priorities,omitempty"`
}

type GlobalSearchResponse struct {
	List               []GlobalSearchResult `json:"list"`
	Total              int                  `json:"total"`
	HasMore            bool                 `json:"hasMore"`
	Facets             *GlobalSearchFacets  `json:"facets,omitempty"`
	UnavailableSources []string             `json:"unavailableSources,omitempty"`
}

type NavigationFavorite struct {
	ID              string    `json:"id"`
	TargetType      string    `json:"targetType"`
	TargetID        string    `json:"targetId,omitempty"`
	PageKey         string    `json:"pageKey,omitempty"`
	SpaceID         string    `json:"spaceId,omitempty"`
	SpaceName       string    `json:"spaceName,omitempty"`
	ProjectID       string    `json:"projectId,omitempty"`
	ProjectName     string    `json:"projectName,omitempty"`
	RequirementID   string    `json:"requirementId,omitempty"`
	RequirementName string    `json:"requirementName,omitempty"`
	CardID          string    `json:"cardId,omitempty"`
	Entity          string    `json:"entity,omitempty"`
	Number          string    `json:"number,omitempty"`
	Title           string    `json:"title"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
	LastUsedAt      time.Time `json:"lastUsedAt"`
}

type PutNavigationFavoriteRequest struct {
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId,omitempty"`
	PageKey    string `json:"pageKey,omitempty"`
	SpaceID    string `json:"spaceId,omitempty"`
	Title      string `json:"title"`
}

type NavigationFavoritesResponse struct {
	List []NavigationFavorite `json:"list"`
}

type NavigationCapabilities struct {
	CanCreateRequirement bool `json:"canCreateRequirement"`
	CanCreateBug         bool `json:"canCreateBug"`
	// TestCaseAccess 用例管理能力位（§9.1 三道门禁之前端入口；nil=未放量）。
	TestCaseAccess *AgentCaseCapabilities `json:"testCaseAccess,omitempty"`
}
