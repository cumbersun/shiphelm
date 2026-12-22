package types

// AgentIterationItem 是迭代的 Agent 侧受控投影。
//
// 存在的理由：需求与 Bug 上都带 iteration_id，但 Agent 此前拿不到迭代清单——
// 既没法按迭代过滤，也没法在建单时指定迭代，只能把那个 ID 当无意义字符串看。
// 对标 Linear list_cycles。
type AgentIterationItem struct {
	Version       string `json:"version,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	DisplayName   string `json:"display_name,omitempty"`
	Year          int    `json:"year"`
	Sequence      int    `json:"sequence"`
	IterationType string `json:"iteration_type"`
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	// Phases 只在 include_phases=true 时有值。
	Phases []AgentIterationPhase `json:"phases,omitempty"`
}

type AgentIterationWindow struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Keyword string `json:"keyword,omitempty"`
	Source  string `json:"source,omitempty"`
}
type AgentIterationCalendar struct {
	Week   AgentIterationWindow `json:"week"`
	Biweek AgentIterationWindow `json:"biweek"`
}
type AgentIterationListRequest struct {
	Calendar      *AgentIterationCalendar `json:"calendar,omitempty"`
	ID            string                  `json:"id,omitempty"`
	Year          int                     `json:"year,omitempty"`
	IterationType string                  `json:"iteration_type,omitempty"`
	// IncludePhases 额外带出各迭代的阶段起止（REQ-3774 G-2）。
	// 迭代本身只有整体起止；"研发到哪天、测试到哪天"落在迭代日历上，
	// 排期类问题没有这一段就答不了。默认不带：多一次查询、多一层嵌套，不问就不给。
	IncludePhases bool `json:"include_phases,omitempty"`
}

// AgentIterationPhase 是迭代内一个阶段的起止日期。
type AgentIterationPhase struct {
	Key       string `json:"key"`
	IsManual  bool   `json:"is_manual"`
	StartDate string `json:"start_date,omitempty"`
	EndDate   string `json:"end_date,omitempty"`
}

type AgentIterationListResponse struct {
	Total      int                  `json:"total"`
	Iterations []AgentIterationItem `json:"iterations"`
}

// AgentRequirementArtifact 是需求产物（方案稿、PRD、测试报告等）的 Agent 侧投影。
//
// 刻意不含正文 Body：产物正文可能很大，整份列表带正文会瞬间撑爆响应预算。
// 需要读正文时用 codrive.artifact.get 按 artifact_id 单取，或走 context.search/read。
type AgentRequirementArtifact struct {
	ID string `json:"id"`
	// No 是可读编号 ART-123（REQ-3774 A）。回填完成前可能为空。
	No           string `json:"no,omitempty"`
	Name         string `json:"name"`
	FileName     string `json:"file_name,omitempty"`
	ArtifactType string `json:"artifact_type,omitempty"`
	ArtifactKind string `json:"artifact_kind,omitempty"`
	Format       string `json:"format,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
	WorkItemID   string `json:"work_item_id,omitempty"`
	ProducerName string `json:"producer_name,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

type AgentRequirementArtifactsRequest struct {
	RequirementID string `json:"requirement_id"`
	WorkItemID    string `json:"work_item_id,omitempty"`
	ArtifactType  string `json:"artifact_type,omitempty"`
}

type AgentRequirementArtifactsResponse struct {
	RequirementID string                     `json:"requirement_id"`
	Total         int                        `json:"total"`
	Artifacts     []AgentRequirementArtifact `json:"artifacts"`
}

// AgentLarkDocumentBlocksRequest 读取飞书新版文档（docx）全部块的分页入参。
// 对应 Open API：GET /open-apis/docx/v1/documents/:document_id/blocks。
type AgentLarkDocumentBlocksRequest struct {
	DocumentID         string `json:"document_id"`
	PageSize           int    `json:"page_size,omitempty"`
	PageToken          string `json:"page_token,omitempty"`
	DocumentRevisionID *int   `json:"document_revision_id,omitempty"`
}

// AgentLarkDocumentBlock 是块的 Agent 侧投影：结构 + 可读正文，不含样式树。
type AgentLarkDocumentBlock struct {
	BlockID   string   `json:"block_id"`
	ParentID  string   `json:"parent_id,omitempty"`
	Children  []string `json:"children,omitempty"`
	BlockType int      `json:"block_type"`
	Text      string   `json:"text,omitempty"`
}

type AgentLarkDocumentBlocksResponse struct {
	DocumentID string                   `json:"document_id"`
	Blocks     []AgentLarkDocumentBlock `json:"blocks"`
	HasMore    bool                     `json:"has_more"`
	PageToken  string                   `json:"page_token,omitempty"`
}

// AgentLarkSpreadsheetSheetsRequest 读取飞书电子表格全部工作表的入参。
// 对应 Open API：GET /open-apis/sheets/v3/spreadsheets/:spreadsheet_token/sheets/query。
type AgentLarkSpreadsheetSheetsRequest struct {
	SpreadsheetToken string `json:"spreadsheet_token"`
}

// AgentLarkSpreadsheetSheetGridProperties 是工作表网格属性投影。
type AgentLarkSpreadsheetSheetGridProperties struct {
	FrozenRowCount    int `json:"frozen_row_count"`
	FrozenColumnCount int `json:"frozen_column_count"`
	RowCount          int `json:"row_count"`
	ColumnCount       int `json:"column_count"`
}

// AgentLarkSpreadsheetSheet 是工作表的 Agent 侧投影。
type AgentLarkSpreadsheetSheet struct {
	SheetID        string                                   `json:"sheet_id"`
	Title          string                                   `json:"title"`
	Index          int                                      `json:"index"`
	Hidden         bool                                     `json:"hidden"`
	ResourceType   string                                   `json:"resource_type,omitempty"`
	GridProperties *AgentLarkSpreadsheetSheetGridProperties `json:"grid_properties,omitempty"`
}

type AgentLarkSpreadsheetSheetsResponse struct {
	SpreadsheetToken string                      `json:"spreadsheet_token"`
	Sheets           []AgentLarkSpreadsheetSheet `json:"sheets"`
	Total            int                         `json:"total"`
}

// AgentLarkSpreadsheetValuesRequest 读取飞书电子表格单个范围的入参。
// 对应 Open API：GET /open-apis/sheets/v2/spreadsheets/:spreadsheetToken/values/:range。
type AgentLarkSpreadsheetValuesRequest struct {
	SpreadsheetToken     string `json:"spreadsheet_token"`
	Range                string `json:"range"`
	ValueRenderOption    string `json:"value_render_option,omitempty"`
	DateTimeRenderOption string `json:"date_time_render_option,omitempty"`
}

// AgentLarkSpreadsheetValueRange 是单范围值投影。
type AgentLarkSpreadsheetValueRange struct {
	MajorDimension string          `json:"major_dimension,omitempty"`
	Range          string          `json:"range,omitempty"`
	Revision       int             `json:"revision"`
	Values         [][]interface{} `json:"values"`
}

type AgentLarkSpreadsheetValuesResponse struct {
	SpreadsheetToken string                         `json:"spreadsheet_token"`
	Revision         int                            `json:"revision"`
	ValueRange       AgentLarkSpreadsheetValueRange `json:"value_range"`
}

// AgentLarkBitableRecordsRequest 查询飞书多维表格记录的入参。
// 对应 Open API：POST /open-apis/bitable/v1/apps/:app_token/tables/:table_id/records/search。
type AgentLarkBitableRecordsRequest struct {
	AppToken        string                  `json:"app_token"`
	TableID         string                  `json:"table_id"`
	PageSize        int                     `json:"page_size,omitempty"`
	PageToken       string                  `json:"page_token,omitempty"`
	ViewID          string                  `json:"view_id,omitempty"`
	FieldNames      []string                `json:"field_names,omitempty"`
	Sort            []AgentLarkBitableSort  `json:"sort,omitempty"`
	Filter          *AgentLarkBitableFilter `json:"filter,omitempty"`
	AutomaticFields *bool                   `json:"automatic_fields,omitempty"`
}

// AgentLarkBitableSort 排序条件。
type AgentLarkBitableSort struct {
	FieldName string `json:"field_name"`
	Desc      bool   `json:"desc,omitempty"`
}

// AgentLarkBitableFilter 筛选条件。
type AgentLarkBitableFilter struct {
	Conjunction string                      `json:"conjunction"`
	Conditions  []AgentLarkBitableCondition `json:"conditions,omitempty"`
}

// AgentLarkBitableCondition 单条筛选。
type AgentLarkBitableCondition struct {
	FieldName string   `json:"field_name"`
	Operator  string   `json:"operator"`
	Value     []string `json:"value,omitempty"`
}

// AgentLarkBitablePerson 人员投影。
type AgentLarkBitablePerson struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	EnName    string `json:"en_name,omitempty"`
	Email     string `json:"email,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// AgentLarkBitableRecord 单条记录投影。
type AgentLarkBitableRecord struct {
	RecordID         string                  `json:"record_id"`
	Fields           map[string]interface{}  `json:"fields"`
	CreatedBy        *AgentLarkBitablePerson `json:"created_by,omitempty"`
	CreatedTime      *int64                  `json:"created_time,omitempty"`
	LastModifiedBy   *AgentLarkBitablePerson `json:"last_modified_by,omitempty"`
	LastModifiedTime *int64                  `json:"last_modified_time,omitempty"`
}

type AgentLarkBitableRecordsResponse struct {
	AppToken  string                   `json:"app_token"`
	TableID   string                   `json:"table_id"`
	Items     []AgentLarkBitableRecord `json:"items"`
	HasMore   bool                     `json:"has_more"`
	PageToken string                   `json:"page_token,omitempty"`
	Total     int                      `json:"total"`
}

// AgentLarkWikiNodeRequest 获取飞书知识库节点信息的入参。
// 对应 Open API：GET /open-apis/wiki/v2/spaces/get_node。
type AgentLarkWikiNodeRequest struct {
	Token string `json:"token"`
}

// AgentLarkWikiNode 是知识库节点的 Agent 侧投影。
type AgentLarkWikiNode struct {
	SpaceID         string `json:"space_id"`
	NodeToken       string `json:"node_token"`
	ObjToken        string `json:"obj_token"`
	ObjType         string `json:"obj_type"`
	ParentNodeToken string `json:"parent_node_token,omitempty"`
	NodeType        string `json:"node_type,omitempty"`
	OriginNodeToken string `json:"origin_node_token,omitempty"`
	OriginSpaceID   string `json:"origin_space_id,omitempty"`
	HasChild        bool   `json:"has_child"`
	Title           string `json:"title,omitempty"`
	ObjCreateTime   string `json:"obj_create_time,omitempty"`
	ObjEditTime     string `json:"obj_edit_time,omitempty"`
	NodeCreateTime  string `json:"node_create_time,omitempty"`
	Creator         string `json:"creator,omitempty"`
	Owner           string `json:"owner,omitempty"`
}

type AgentLarkWikiNodeResponse struct {
	Token string            `json:"token"`
	Node  AgentLarkWikiNode `json:"node"`
}
