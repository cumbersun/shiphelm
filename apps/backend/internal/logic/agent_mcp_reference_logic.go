package logic

import (
	"database/sql"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/iteration"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/types"
)

// ListIterations 读迭代清单，复用平台 IterationLogic，不另写查询。
func (l *AgentMCPLogic) ListIterations(req *types.AgentIterationListRequest) (*types.AgentIterationListResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return l.listAgentIterationsSnapshot(req)
	}
	var out *types.AgentIterationListResponse
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(db *gorm.DB) error {
		logic := *l
		logic.svcCtx = &svc.ServiceContext{DefaultDB: db}
		var e error
		out, e = logic.listAgentIterationsSnapshot(req)
		return e
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return out, err
}
func (l *AgentMCPLogic) listAgentIterationsSnapshot(req *types.AgentIterationListRequest) (*types.AgentIterationListResponse, error) {
	if req == nil {
		req = &types.AgentIterationListRequest{}
	}
	// 类型合法性交给平台的 iteration.NormalizeType 判定，不在 Agent 侧另抄一份枚举：
	// 我起初照着想象写了 normal/hotfix，而平台实际只认 week/biweek，
	// 传"合法"的枚举值反而换来一个 PLATFORM_5XX。复用同一份判定就不会再漂。
	iterationType := ""
	if raw := strings.TrimSpace(req.IterationType); raw != "" {
		normalized, err := iteration.NormalizeType(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: iteration_type must be week or biweek", ErrAgentValidation)
		}
		iterationType = normalized
	}
	year := ""
	if req.Year != 0 {
		// 年份明显越界时当场拒绝：错误的年份只会安静地返回空列表，
		// 让模型以为"这一年没有迭代"，而不是意识到自己填错了。
		if req.Year < 2000 || req.Year > 2100 {
			return nil, fmt.Errorf("%w: year must be between 2000 and 2100", ErrAgentValidation)
		}
		year = strconv.Itoa(req.Year)
	}
	var resp *types.ListIterationsResponse
	var err error
	if req.Calendar != nil {
		if req.ID != "" || iterationType != "" || year != "" {
			return nil, ErrAgentValidation
		}
		calendar := NewIterationCalendarLogic(l.ctx, l.svcCtx)
		resp = &types.ListIterationsResponse{}
		for _, section := range []struct {
			kind   string
			window types.AgentIterationWindow
		}{{"week", req.Calendar.Week}, {"biweek", req.Calendar.Biweek}} {
			w := section.window
			start, firstErr := iteration.ParseDate(w.From)
			end, lastErr := iteration.ParseDate(w.To)
			if firstErr != nil || lastErr != nil || end.Before(start) || (w.Source != "" && w.Source != "auto" && w.Source != "manual") {
				return nil, ErrAgentValidation
			}
			rows, e := calendar.List(w.From, w.To)
			if e != nil {
				return nil, e
			}
			keyword := strings.ToLower(strings.TrimSpace(w.Keyword))
			for _, entry := range rows.List {
				row := entry.Iteration
				if row.IterationType != section.kind || (w.Source != "" && w.Source != row.Source) {
					continue
				}
				display := row.Name
				if y := strconv.Itoa(row.Year); !strings.HasPrefix(display, y) {
					display = y + " " + display
				}
				if !strings.Contains(strings.ToLower(display), keyword) {
					continue
				}
				resp.List = append(resp.List, row)
			}
		}
	} else if req.ID != "" {
		if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
			return nil, fmt.Errorf("iteration database unavailable")
		}
		if !agentMissionUUID(req.ID) {
			return nil, ErrAgentValidation
		}
		var row model.Iteration
		err = l.svcCtx.DefaultDB.WithContext(l.ctx).Where("id=? AND deleted_at IS NULL", req.ID).First(&row).Error
		resp = &types.ListIterationsResponse{List: []types.IterationDTO{toIterationDTO(row, nil)}}
	} else {
		resp, err = NewIterationLogic(l.ctx, l.svcCtx).List(year, iterationType)
	}
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentIterationItem, 0, len(resp.List))
	for _, row := range resp.List {
		items = append(items, types.AgentIterationItem{
			ID: row.ID, Name: row.Name, DisplayName: row.DisplayName,
			Year: row.Year, Sequence: row.Sequence, IterationType: row.IterationType,
			StartDate: row.StartDate, EndDate: row.EndDate,
		})
	}

	if l.svcCtx != nil && l.svcCtx.DefaultDB != nil && len(items) > 0 {
		ids := []string{}
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		versions, e := l.iterationVersions(ids)
		if e != nil {
			return nil, e
		}
		for i := range items {
			items[i].Version = versions[items[i].ID]
		}
	}
	if req.IncludePhases {
		l.attachAgentIterationPhases(items)
	}
	return &types.AgentIterationListResponse{Total: len(items), Iterations: items}, nil
}

// ListRequirementArtifacts 读需求下的产物清单（方案稿、PRD、测试报告等）。
// 只给元信息不给正文——正文走 codrive.artifact.get 或 context.read 单取。
func (l *AgentMCPLogic) ListRequirementArtifacts(req *types.AgentRequirementArtifactsRequest) (*types.AgentRequirementArtifactsResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	requirementID, err := l.resolveAgentRequirementRef(req.RequirementID)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
		return nil, err
	}
	// REQ-3774 A：过滤条件也收 WI-123。
	workItemID, err := l.resolveAgentWorkItemRef(req.WorkItemID)
	if err != nil {
		return nil, err
	}
	resp, err := l.lifecycle.ListRequirementArtifacts(requirementID, types.ListRequirementArtifactsQuery{
		WorkItemID:   strings.TrimSpace(workItemID),
		ArtifactType: strings.TrimSpace(req.ArtifactType),
	})
	if err != nil {
		return nil, err
	}
	// 需求页的文档直接挂在 requirement 上，不属于任何 work item。
	// 未限定工作项时合并两处清单；直属文档由平台限定为 FINAL。
	artifactType := normalizeRequirementArtifactTypeQuery(req.ArtifactType)
	if workItemID == "" && (artifactType == "" || artifactType == types.ArtifactTypeFinal) {
		documents, err := l.lifecycle.ListRequirementArtifacts(requirementID, types.ListRequirementArtifactsQuery{Scope: "requirement"})
		if err != nil {
			return nil, err
		}
		resp.Artifacts = append(resp.Artifacts, documents.Artifacts...)
	}
	items := make([]types.AgentRequirementArtifact, 0, len(resp.Artifacts))
	// 先把整页的编号一次查回来。逐条查是 N+1，一页几十条就是几十个往返。
	artifactIDs := make([]string, 0, len(resp.Artifacts))
	for _, row := range resp.Artifacts {
		artifactIDs = append(artifactIDs, firstNonEmpty(
			strings.TrimSpace(row.ArtifactID), strings.TrimSpace(row.DocumentID), strings.TrimSpace(row.ID)))
	}
	artifactNos := l.agentArtifactNos(artifactIDs)
	for _, row := range resp.Artifacts {
		item := types.AgentRequirementArtifact{
			// 产物在不同来源下 ID 落在不同字段（artifactId / documentId / id）；
			// 取第一个非空的，否则模型拿到空 ID 没法继续 artifact.get。
			ID:           firstNonEmpty(strings.TrimSpace(row.ArtifactID), strings.TrimSpace(row.DocumentID), strings.TrimSpace(row.ID)),
			Name:         row.Name,
			FileName:     row.FileName,
			ArtifactType: row.ArtifactType,
			ArtifactKind: row.ArtifactKind,
			Format:       row.Format,
			MimeType:     row.MimeType,
			SizeBytes:    row.SizeBytes,
			WorkItemID:   row.WorkItemID,
			CreatedAt:    agentEpochSeconds(row.CreatedAt),
			UpdatedAt:    agentEpochSeconds(row.UpdatedAt),
		}
		if row.Producer != nil {
			item.ProducerName = strings.TrimSpace(row.Producer.Username)
		}
		item.No = artifactNos[item.ID]
		items = append(items, item)
	}
	return &types.AgentRequirementArtifactsResponse{
		RequirementID: requirementID, Total: len(items), Artifacts: items,
	}, nil
}

// agentEpochSeconds：产物侧时间戳是**秒**（lifecycle_documents.go 用的 .Unix()），
// 不是毫秒。拿 UnixMilli 解析秒不会报错，只会安静地给出 1970 年附近的时间。
func agentEpochSeconds(seconds int64) string {
	if seconds <= 0 {
		return ""
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

const (
	agentLarkDocumentBlocksDefaultPageSize = 100
	agentLarkDocumentBlocksMaxPageSize     = 500
)

// ListLarkDocumentBlocks 分页读取飞书新版文档全部块。
// 只做协议适配与入参校验；文档可见性由飞书应用授权决定（tenant_access_token）。
func (l *AgentMCPLogic) ListLarkDocumentBlocks(req *types.AgentLarkDocumentBlocksRequest) (*types.AgentLarkDocumentBlocksResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	documentID := strings.TrimSpace(req.DocumentID)
	if documentID == "" {
		return nil, fmt.Errorf("%w: document_id is required", ErrAgentValidation)
	}
	pageSize := req.PageSize
	if pageSize < 0 {
		return nil, fmt.Errorf("%w: page_size must be >= 0", ErrAgentValidation)
	}
	if pageSize == 0 {
		pageSize = agentLarkDocumentBlocksDefaultPageSize
	}
	if pageSize > agentLarkDocumentBlocksMaxPageSize {
		return nil, fmt.Errorf("%w: page_size must not exceed %d", ErrAgentValidation, agentLarkDocumentBlocksMaxPageSize)
	}
	revisionID := -1
	if req.DocumentRevisionID != nil {
		revisionID = *req.DocumentRevisionID
		if revisionID < -1 {
			return nil, fmt.Errorf("%w: document_revision_id must be >= -1", ErrAgentValidation)
		}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.LarkMcpOpenAPIClient == nil || !l.svcCtx.LarkMcpOpenAPIClient.Ready() {
		return nil, fmt.Errorf("%w: lark open api is not configured", ErrContextSourceUnavailable)
	}

	result, err := l.svcCtx.LarkMcpOpenAPIClient.ListDocumentBlocks(l.ctx, larkopenapi.ListDocumentBlocksParams{
		DocumentID:         documentID,
		PageSize:           pageSize,
		PageToken:          strings.TrimSpace(req.PageToken),
		DocumentRevisionID: revisionID,
		// Application-scoped IDs avoid requesting employee identifiers, which
		// require unrelated directory permissions even for a document read.
		UserIDType: "open_id",
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContextSourceUnavailable, err)
	}
	blocks := make([]types.AgentLarkDocumentBlock, 0, len(result.Items))
	for _, item := range result.Items {
		blocks = append(blocks, types.AgentLarkDocumentBlock{
			BlockID:   item.BlockID,
			ParentID:  item.ParentID,
			Children:  item.Children,
			BlockType: item.BlockType,
			Text:      item.Text,
		})
	}
	return &types.AgentLarkDocumentBlocksResponse{
		DocumentID: documentID,
		Blocks:     blocks,
		HasMore:    result.HasMore,
		PageToken:  result.PageToken,
	}, nil
}

// ListLarkSpreadsheetSheets 获取飞书电子表格下全部工作表。
// 只做协议适配与入参校验；表格可见性由飞书应用授权决定（tenant_access_token）。
func (l *AgentMCPLogic) ListLarkSpreadsheetSheets(req *types.AgentLarkSpreadsheetSheetsRequest) (*types.AgentLarkSpreadsheetSheetsResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	spreadsheetToken := strings.TrimSpace(req.SpreadsheetToken)
	if spreadsheetToken == "" {
		return nil, fmt.Errorf("%w: spreadsheet_token is required", ErrAgentValidation)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.LarkMcpOpenAPIClient == nil || !l.svcCtx.LarkMcpOpenAPIClient.Ready() {
		return nil, fmt.Errorf("%w: lark open api is not configured", ErrContextSourceUnavailable)
	}

	result, err := l.svcCtx.LarkMcpOpenAPIClient.QuerySpreadsheetSheets(l.ctx, larkopenapi.QuerySpreadsheetSheetsParams{
		SpreadsheetToken: spreadsheetToken,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContextSourceUnavailable, err)
	}
	sheets := make([]types.AgentLarkSpreadsheetSheet, 0, len(result.Sheets))
	for _, item := range result.Sheets {
		sheet := types.AgentLarkSpreadsheetSheet{
			SheetID:      item.SheetID,
			Title:        item.Title,
			Index:        item.Index,
			Hidden:       item.Hidden,
			ResourceType: item.ResourceType,
		}
		if item.GridProperties != nil {
			sheet.GridProperties = &types.AgentLarkSpreadsheetSheetGridProperties{
				FrozenRowCount:    item.GridProperties.FrozenRowCount,
				FrozenColumnCount: item.GridProperties.FrozenColumnCount,
				RowCount:          item.GridProperties.RowCount,
				ColumnCount:       item.GridProperties.ColumnCount,
			}
		}
		sheets = append(sheets, sheet)
	}
	return &types.AgentLarkSpreadsheetSheetsResponse{
		SpreadsheetToken: spreadsheetToken,
		Sheets:           sheets,
		Total:            len(sheets),
	}, nil
}

var (
	agentLarkSpreadsheetValueRenderOptions = map[string]struct{}{
		"ToString":         {},
		"FormattedValue":   {},
		"Formula":          {},
		"UnformattedValue": {},
	}
	agentLarkSpreadsheetDateTimeRenderOptions = map[string]struct{}{
		"FormattedString": {},
	}
)

// ReadLarkSpreadsheetValues 读取飞书电子表格单个范围的值。
// 只做协议适配与入参校验；表格可见性由飞书应用授权决定（tenant_access_token）。
func (l *AgentMCPLogic) ReadLarkSpreadsheetValues(req *types.AgentLarkSpreadsheetValuesRequest) (*types.AgentLarkSpreadsheetValuesResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	spreadsheetToken := strings.TrimSpace(req.SpreadsheetToken)
	if spreadsheetToken == "" {
		return nil, fmt.Errorf("%w: spreadsheet_token is required", ErrAgentValidation)
	}
	rangeSpec := strings.TrimSpace(req.Range)
	if rangeSpec == "" {
		return nil, fmt.Errorf("%w: range is required", ErrAgentValidation)
	}
	valueRenderOption := strings.TrimSpace(req.ValueRenderOption)
	if valueRenderOption != "" {
		if _, ok := agentLarkSpreadsheetValueRenderOptions[valueRenderOption]; !ok {
			return nil, fmt.Errorf("%w: value_render_option must be one of ToString, FormattedValue, Formula, UnformattedValue", ErrAgentValidation)
		}
	}
	dateTimeRenderOption := strings.TrimSpace(req.DateTimeRenderOption)
	if dateTimeRenderOption != "" {
		if _, ok := agentLarkSpreadsheetDateTimeRenderOptions[dateTimeRenderOption]; !ok {
			return nil, fmt.Errorf("%w: date_time_render_option must be FormattedString", ErrAgentValidation)
		}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.LarkMcpOpenAPIClient == nil || !l.svcCtx.LarkMcpOpenAPIClient.Ready() {
		return nil, fmt.Errorf("%w: lark open api is not configured", ErrContextSourceUnavailable)
	}

	result, err := l.svcCtx.LarkMcpOpenAPIClient.ReadSpreadsheetValues(l.ctx, larkopenapi.ReadSpreadsheetValuesParams{
		SpreadsheetToken:     spreadsheetToken,
		Range:                rangeSpec,
		ValueRenderOption:    valueRenderOption,
		DateTimeRenderOption: dateTimeRenderOption,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContextSourceUnavailable, err)
	}
	values := result.ValueRange.Values
	if values == nil {
		values = [][]interface{}{}
	}
	spreadsheetTokenOut := strings.TrimSpace(result.SpreadsheetToken)
	if spreadsheetTokenOut == "" {
		spreadsheetTokenOut = spreadsheetToken
	}
	return &types.AgentLarkSpreadsheetValuesResponse{
		SpreadsheetToken: spreadsheetTokenOut,
		Revision:         result.Revision,
		ValueRange: types.AgentLarkSpreadsheetValueRange{
			MajorDimension: result.ValueRange.MajorDimension,
			Range:          result.ValueRange.Range,
			Revision:       result.ValueRange.Revision,
			Values:         values,
		},
	}, nil
}

const (
	agentLarkBitableRecordsDefaultPageSize = 100
	agentLarkBitableRecordsMaxPageSize     = 500
)

var (
	agentLarkBitableFilterConjunctions = map[string]struct{}{
		"and": {},
		"or":  {},
	}
	agentLarkBitableFilterOperators = map[string]struct{}{
		"is":             {},
		"isNot":          {},
		"contains":       {},
		"doesNotContain": {},
		"isEmpty":        {},
		"isNotEmpty":     {},
		"isGreater":      {},
		"isGreaterEqual": {},
		"isLess":         {},
		"isLessEqual":    {},
	}
)

// SearchLarkBitableRecords 查询飞书多维表格数据表记录。
// 只做协议适配与入参校验；表格可见性由飞书应用授权决定（tenant_access_token）。
func (l *AgentMCPLogic) SearchLarkBitableRecords(req *types.AgentLarkBitableRecordsRequest) (*types.AgentLarkBitableRecordsResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	appToken := strings.TrimSpace(req.AppToken)
	if appToken == "" {
		return nil, fmt.Errorf("%w: app_token is required", ErrAgentValidation)
	}
	tableID := strings.TrimSpace(req.TableID)
	if tableID == "" {
		return nil, fmt.Errorf("%w: table_id is required", ErrAgentValidation)
	}
	pageSize := req.PageSize
	if pageSize < 0 {
		return nil, fmt.Errorf("%w: page_size must be >= 0", ErrAgentValidation)
	}
	if pageSize == 0 {
		pageSize = agentLarkBitableRecordsDefaultPageSize
	}
	if pageSize > agentLarkBitableRecordsMaxPageSize {
		return nil, fmt.Errorf("%w: page_size must not exceed %d", ErrAgentValidation, agentLarkBitableRecordsMaxPageSize)
	}
	if req.Filter != nil {
		conjunction := strings.TrimSpace(req.Filter.Conjunction)
		if conjunction == "" {
			return nil, fmt.Errorf("%w: filter.conjunction is required when filter is set", ErrAgentValidation)
		}
		if _, ok := agentLarkBitableFilterConjunctions[conjunction]; !ok {
			return nil, fmt.Errorf("%w: filter.conjunction must be and or or", ErrAgentValidation)
		}
		for _, condition := range req.Filter.Conditions {
			if strings.TrimSpace(condition.FieldName) == "" {
				return nil, fmt.Errorf("%w: filter.conditions[].field_name is required", ErrAgentValidation)
			}
			operator := strings.TrimSpace(condition.Operator)
			if operator == "" {
				return nil, fmt.Errorf("%w: filter.conditions[].operator is required", ErrAgentValidation)
			}
			if _, ok := agentLarkBitableFilterOperators[operator]; !ok {
				return nil, fmt.Errorf("%w: filter.conditions[].operator is unsupported", ErrAgentValidation)
			}
		}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.LarkMcpOpenAPIClient == nil || !l.svcCtx.LarkMcpOpenAPIClient.Ready() {
		return nil, fmt.Errorf("%w: lark open api is not configured", ErrContextSourceUnavailable)
	}

	params := larkopenapi.SearchBitableRecordsParams{
		AppToken:   appToken,
		TableID:    tableID,
		PageSize:   pageSize,
		PageToken:  strings.TrimSpace(req.PageToken),
		ViewID:     strings.TrimSpace(req.ViewID),
		FieldNames: req.FieldNames,
	}
	if len(req.Sort) > 0 {
		params.Sort = make([]larkopenapi.BitableSort, 0, len(req.Sort))
		for _, item := range req.Sort {
			params.Sort = append(params.Sort, larkopenapi.BitableSort{
				FieldName: item.FieldName,
				Desc:      item.Desc,
			})
		}
	}
	if req.Filter != nil {
		filter := &larkopenapi.BitableFilter{
			Conjunction: strings.TrimSpace(req.Filter.Conjunction),
		}
		if len(req.Filter.Conditions) > 0 {
			filter.Conditions = make([]larkopenapi.BitableCondition, 0, len(req.Filter.Conditions))
			for _, item := range req.Filter.Conditions {
				filter.Conditions = append(filter.Conditions, larkopenapi.BitableCondition{
					FieldName: item.FieldName,
					Operator:  item.Operator,
					Value:     item.Value,
				})
			}
		}
		params.Filter = filter
	}
	if req.AutomaticFields != nil {
		params.AutomaticFields = *req.AutomaticFields
		params.AutomaticFieldsSet = true
	}

	result, err := l.svcCtx.LarkMcpOpenAPIClient.SearchBitableRecords(l.ctx, params)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContextSourceUnavailable, err)
	}
	items := make([]types.AgentLarkBitableRecord, 0, len(result.Items))
	for _, item := range result.Items {
		record := types.AgentLarkBitableRecord{
			RecordID:         item.RecordID,
			Fields:           item.Fields,
			CreatedTime:      item.CreatedTime,
			LastModifiedTime: item.LastModifiedTime,
		}
		if record.Fields == nil {
			record.Fields = map[string]interface{}{}
		}
		if item.CreatedBy != nil {
			record.CreatedBy = &types.AgentLarkBitablePerson{
				ID:        item.CreatedBy.ID,
				Name:      item.CreatedBy.Name,
				EnName:    item.CreatedBy.EnName,
				Email:     item.CreatedBy.Email,
				AvatarURL: item.CreatedBy.AvatarURL,
			}
		}
		if item.LastModifiedBy != nil {
			record.LastModifiedBy = &types.AgentLarkBitablePerson{
				ID:        item.LastModifiedBy.ID,
				Name:      item.LastModifiedBy.Name,
				EnName:    item.LastModifiedBy.EnName,
				Email:     item.LastModifiedBy.Email,
				AvatarURL: item.LastModifiedBy.AvatarURL,
			}
		}
		items = append(items, record)
	}
	return &types.AgentLarkBitableRecordsResponse{
		AppToken:  appToken,
		TableID:   tableID,
		Items:     items,
		HasMore:   result.HasMore,
		PageToken: result.PageToken,
		Total:     result.Total,
	}, nil
}

// GetLarkWikiNode 获取飞书知识库节点信息。
// 只做协议适配与入参校验；节点可见性由飞书应用授权决定（tenant_access_token）。
// 典型用途：wiki URL 中的 token 解析为真实文档 obj_token / obj_type（docx / sheet / bitable 等）。
func (l *AgentMCPLogic) GetLarkWikiNode(req *types.AgentLarkWikiNodeRequest) (*types.AgentLarkWikiNodeResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		return nil, fmt.Errorf("%w: token is required", ErrAgentValidation)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.LarkMcpOpenAPIClient == nil || !l.svcCtx.LarkMcpOpenAPIClient.Ready() {
		return nil, fmt.Errorf("%w: lark open api is not configured", ErrContextSourceUnavailable)
	}

	result, err := l.svcCtx.LarkMcpOpenAPIClient.GetWikiNode(l.ctx, larkopenapi.GetWikiNodeParams{
		Token: token,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContextSourceUnavailable, err)
	}
	node := result.Node
	return &types.AgentLarkWikiNodeResponse{
		Token: token,
		Node: types.AgentLarkWikiNode{
			SpaceID:         node.SpaceID,
			NodeToken:       node.NodeToken,
			ObjToken:        node.ObjToken,
			ObjType:         node.ObjType,
			ParentNodeToken: node.ParentNodeToken,
			NodeType:        node.NodeType,
			OriginNodeToken: node.OriginNodeToken,
			OriginSpaceID:   node.OriginSpaceID,
			HasChild:        node.HasChild,
			Title:           node.Title,
			ObjCreateTime:   node.ObjCreateTime,
			ObjEditTime:     node.ObjEditTime,
			NodeCreateTime:  node.NodeCreateTime,
			Creator:         node.Creator,
			Owner:           node.Owner,
		},
	}, nil
}
