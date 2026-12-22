package types

// ContextV1InputRef identifies a Context scope or read target. ObjectType is
// authoritative; callers cannot ask the backend to guess a table from an ID.
type ContextV1InputRef struct {
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
}

type ContextV1BrowseFilters struct {
	ObjectTypes []string `json:"object_types,omitempty"`
}

type ContextV1BrowseRequest struct {
	Scope   ContextV1InputRef      `json:"scope"`
	Filters ContextV1BrowseFilters `json:"filters,omitempty"`
	Limit   int                    `json:"limit,omitempty"`
	Cursor  string                 `json:"cursor,omitempty"`
}

type ContextV1ObjectRef struct {
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
	Title      string `json:"title"`
}

type ContextV1BrowseItem struct {
	ObjectType         string               `json:"object_type"`
	ObjectID           string               `json:"object_id"`
	Title              string               `json:"title"`
	DescriptionPreview *string              `json:"description_preview"`
	Path               []ContextV1ObjectRef `json:"path"`
	PathText           string               `json:"path_text"`
	Status             string               `json:"status,omitempty"`
	DocumentType       string               `json:"document_type,omitempty"`
	Format             string               `json:"format,omitempty"`
	UpdatedAt          string               `json:"updated_at"`
}

type ContextV1BrowsePage struct {
	Limit         int     `json:"limit"`
	ReturnedCount int     `json:"returned_count"`
	HasMore       bool    `json:"has_more"`
	NextCursor    *string `json:"next_cursor"`
}

type ContextV1BrowseResponse struct {
	Scope ContextV1ObjectRef    `json:"scope"`
	Items []ContextV1BrowseItem `json:"items"`
	Page  ContextV1BrowsePage   `json:"page"`
}

type ContextV1ReadRequest struct {
	Target *ContextV1InputRef `json:"target,omitempty"`
	Cursor string             `json:"cursor,omitempty"`
}

type ContextV1ReadTarget struct {
	ObjectType  string `json:"object_type"`
	ObjectID    string `json:"object_id"`
	Title       string `json:"title"`
	Revision    string `json:"revision"`
	ContentType string `json:"content_type"`
}

type ContextV1ReadResponse struct {
	Target     ContextV1ReadTarget `json:"target"`
	Content    string              `json:"content"`
	NextCursor *string             `json:"next_cursor"`
}
