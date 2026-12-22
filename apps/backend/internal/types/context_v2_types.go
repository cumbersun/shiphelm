package types

// ContextV2Ref is the only public way to select a scope or constrain search
// sources. Physical stores, collections and object-storage locators are never
// accepted from callers.
type ContextV2Ref struct {
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
}

type ContextV2SearchFilters struct {
	ObjectTypes   []string `json:"object_types,omitempty"`
	Statuses      []string `json:"statuses,omitempty"`
	Assignee      string   `json:"assignee,omitempty"`
	CreatedAtFrom string   `json:"created_at_from,omitempty"`
	CreatedAtTo   string   `json:"created_at_to,omitempty"`
}

type ContextV2SearchRequest struct {
	Query         string                 `json:"query"`
	QueryVariants []string               `json:"query_variants,omitempty"`
	Scope         ContextV2Ref           `json:"scope"`
	Sources       []ContextV2Ref         `json:"sources,omitempty"`
	Filters       ContextV2SearchFilters `json:"filters,omitempty"`
	Limit         int                    `json:"limit,omitempty"`
	Cursor        *string                `json:"cursor,omitempty"`
}

type ContextV2SearchHit struct {
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
	// ObjectNo 是命中对象的可读编号（ART-123 / WI-123 / REQ-123 / BUG-123），取不到就留空。
	//
	// 没有它的时候，模型搜到一份产物后要读全文，手上只有 36 位 uuid 或上千字符的
	// evidence_handle；而 artifact.get / work_item.get 本来就双接受编号。
	// 把编号一并给出来，"搜到 → 精准读"这条路才真正用得上短标识。
	ObjectNo       string `json:"object_no,omitempty"`
	Title          string `json:"title"`
	PathText       string `json:"path_text"`
	Snippet        string `json:"snippet"`
	StartLine      int    `json:"start_line"`
	EndLine        int    `json:"end_line"`
	EvidenceHandle string `json:"evidence_handle"`
}

type ContextV2SearchResponse struct {
	Hits       []ContextV2SearchHit `json:"hits"`
	NextCursor *string              `json:"next_cursor"`
}

type ContextV2LineRange struct {
	StartLine int `json:"start_line"`
	EndLine   int `json:"end_line"`
}

type ContextV2ReadRequest struct {
	EvidenceHandle string             `json:"evidence_handle"`
	Range          ContextV2LineRange `json:"range"`
}

type ContextV2ReadResponse struct {
	EvidenceHandle string `json:"evidence_handle"`
	Content        string `json:"content"`
}
