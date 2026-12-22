package workbench

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

// Service 工作台业务逻辑。
type Service struct {
	repo repo.WorkbenchRepository
}

func NewService(repo repo.WorkbenchRepository) *Service {
	return &Service{repo: repo}
}

const defaultPageSize = 20

// Query 按条件 + 排序 + 分页返回工作项。currentUserID 用于把 assignee 条件里的 "$me" 占位替换为当前用户。
func (s *Service) Query(ctx context.Context, currentUserID string, req *QueryRequest) (*ListResponse, error) {
	page, pageSize := normalizePage(reqInt(req, func(r *QueryRequest) int { return r.Page }), reqInt(req, func(r *QueryRequest) int { return r.PageSize }))
	if s == nil || s.repo == nil || !s.repo.Available() || req == nil {
		return &ListResponse{List: []WorkItemItem{}, Page: page, PageSize: pageSize}, nil
	}

	f := s.buildFilter(ctx, currentUserID, req.Conditions, req.ConditionLogic, req.FilterConditions, req.FilterConditionLogic, req.TaskName, req.Due)
	rows, total, err := s.repo.FindWorkItems(ctx, f, toRepoSort(req.Sort), page, pageSize)
	if err != nil {
		return nil, err
	}

	taskIDs := make([]string, 0, len(rows))
	bugIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.WorkItemType), "bug") {
			bugIDs = append(bugIDs, row.Id)
		} else {
			taskIDs = append(taskIDs, row.Id)
		}
	}
	docsMap, err := s.repo.FindDocsByWorkItems(ctx, taskIDs)
	if err != nil {
		return nil, err
	}
	bugDocsMap, err := s.repo.FindLatestDocsByWorkItems(ctx, bugIDs)
	if err != nil {
		return nil, err
	}
	for id, docs := range bugDocsMap {
		docsMap[id] = docs
	}

	fallbackUserNames, err := s.loadDocUpdaterFallbackUserNames(ctx, rows, docsMap)
	if err != nil {
		return nil, err
	}

	list := make([]WorkItemItem, 0, len(rows))
	for _, row := range rows {
		docs := make([]DocDTO, 0, len(docsMap[row.Id]))
		for _, doc := range docsMap[row.Id] {
			docs = append(docs, toDocWithFallback(doc, row.WorkItemUpdatedBy, fallbackUserNames))
		}
		list = append(list, toItem(row, docs))
	}
	return &ListResponse{List: list, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Service) loadDocUpdaterFallbackUserNames(ctx context.Context, rows []repo.WorkbenchWorkItemRow, docsMap map[string][]repo.WorkbenchDocRow) (map[string]string, error) {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, row := range rows {
		userID := strings.TrimSpace(row.WorkItemUpdatedBy)
		if userID == "" {
			continue
		}
		for _, doc := range docsMap[row.Id] {
			if strings.TrimSpace(doc.UpdatedBy) != "" {
				continue
			}
			if _, ok := seen[userID]; ok {
				continue
			}
			seen[userID] = struct{}{}
			ids = append(ids, userID)
			break
		}
	}
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	return s.repo.FindUserNamesByIDs(ctx, ids)
}

// Counts 按各分组的基线条件批量计数（用于卡片）。
func (s *Service) Counts(ctx context.Context, currentUserID string, req *CountRequest) (*CountResponse, error) {
	resp := &CountResponse{Counts: map[string]int64{}}
	if s == nil || s.repo == nil || !s.repo.Available() || req == nil {
		return resp, nil
	}
	for _, g := range req.Groups {
		f := s.buildFilter(ctx, currentUserID, g.Conditions, g.ConditionLogic, nil, "", g.TaskName, g.Due)
		n, err := s.repo.Count(ctx, f)
		if err != nil {
			return nil, err
		}
		resp.Counts[g.Key] = n
	}
	return resp, nil
}

func (s *Service) buildFilter(ctx context.Context, currentUserID string, conditions []FilterCondition, conditionLogic string, filterConditions []FilterCondition, filterConditionLogic string, taskName string, due *DueFilter) repo.WorkbenchFilter {
	f := repo.WorkbenchFilter{
		Conditions:           toRepoConditions(resolveMeConditions(conditions, currentUserID)),
		ConditionLogic:       normalizeConditionLogic(conditionLogic),
		FilterConditions:     toRepoConditions(resolveMeConditions(filterConditions, currentUserID)),
		FilterConditionLogic: normalizeConditionLogic(filterConditionLogic),
		TaskName:             taskName,
		Due:                  toRepoDue(due),
	}
	return f
}

func normalizeConditionLogic(logic string) string {
	if strings.EqualFold(strings.TrimSpace(logic), string(ConditionLogicOr)) {
		return string(ConditionLogicOr)
	}
	return string(ConditionLogicAnd)
}

func toRepoConditions(conditions []FilterCondition) []repo.WorkbenchFilterCondition {
	if len(conditions) == 0 {
		return nil
	}
	out := make([]repo.WorkbenchFilterCondition, 0, len(conditions))
	for _, c := range conditions {
		out = append(out, repo.WorkbenchFilterCondition{
			SpaceId:      c.SpaceId,
			WorkItemType: c.WorkItemType,
			Field:        c.Field,
			Op:           c.Op,
			Values:       append([]string{}, c.Values...),
		})
	}
	return out
}

func toRepoDue(due *DueFilter) *repo.WorkbenchDueFilter {
	if due == nil {
		return nil
	}
	return &repo.WorkbenchDueFilter{Op: due.Op, Date: due.Date}
}

func toRepoSort(sort *SortSpec) *repo.WorkbenchSortSpec {
	if sort == nil {
		return nil
	}
	return &repo.WorkbenchSortSpec{Field: sort.Field, Order: sort.Order}
}

// resolveMeConditions 把用户字段条件里的 "$me" 占位替换为当前用户 id。
func resolveMeConditions(conditions []FilterCondition, currentUserID string) []FilterCondition {
	if len(conditions) == 0 {
		return conditions
	}
	out := make([]FilterCondition, 0, len(conditions))
	for _, c := range conditions {
		if (c.Field == "assignee" || c.Field == "discoverer") && len(c.Values) > 0 {
			vals := make([]string, 0, len(c.Values))
			for _, v := range c.Values {
				if v == "$me" {
					if currentUserID != "" {
						vals = append(vals, currentUserID)
					}
					continue
				}
				vals = append(vals, v)
			}
			c.Values = vals
		}
		out = append(out, c)
	}
	return out
}

func reqInt(req *QueryRequest, get func(*QueryRequest) int) int {
	if req == nil {
		return 0
	}
	return get(req)
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}

func toItem(row repo.WorkbenchWorkItemRow, docs []DocDTO) WorkItemItem {
	title := row.Title
	if row.WorkItemType == "bug" && row.BugTitle != nil && strings.TrimSpace(*row.BugTitle) != "" {
		title = strings.TrimSpace(*row.BugTitle)
	}
	item := WorkItemItem{
		Id:             row.Id,
		TaskTitle:      title,
		WorkItemType:   row.WorkItemType,
		Status:         row.Status,
		PlannedStartAt: timeToRFC3339(row.PlannedStartAt),
		PlannedEndAt:   timeToRFC3339(row.PlannedEndAt),
		CompletedAt:    timeToRFC3339(row.CompletedAt),
		Requirement: RequirementDTO{
			Id:       row.RequirementId,
			Title:    row.RequirementTitle,
			Priority: row.RequirementPriority,
			Summary:  stringPtrValue(row.RequirementSummary),
		},
		Node: NodeDTO{Id: row.NodeId, CardId: row.NodeCode},
		Docs: append([]DocDTO{}, docs...),
	}
	if row.EstimateDays != nil {
		item.EstimateDays = *row.EstimateDays
	}
	if row.SpaceId != nil {
		item.Requirement.SpaceId = *row.SpaceId
	}
	if row.SpaceName != nil {
		item.Requirement.SpaceName = *row.SpaceName
	}
	if row.NodeTitle != nil {
		item.Node.Title = *row.NodeTitle
	}
	if row.AssigneeUserId != nil && *row.AssigneeUserId != "" {
		name := ""
		if row.AssigneeName != nil {
			name = *row.AssigneeName
		}
		item.Assignee = &AssigneeDTO{Id: *row.AssigneeUserId, Name: name}
	}
	if row.BugId != nil && strings.TrimSpace(*row.BugId) != "" {
		item.Bug = &BugDTO{
			Id:                strings.TrimSpace(*row.BugId),
			BugNo:             stringPtrValue(row.BugNo),
			Title:             stringPtrValue(row.BugTitle),
			Status:            stringPtrValue(row.BugStatus),
			Severity:          bugSeverityLabel(stringPtrValue(row.BugSeverity)),
			BugType:           stringPtrValue(row.BugType),
			ClientType:        stringPtrValue(row.BugClientType),
			PrimaryBusinessId: stringPtrValue(row.BugPrimaryBusinessId),
			DiscoveryMethod:   stringPtrValue(row.BugDiscoveryMethod),
			DiscoveryPhase:    stringPtrValue(row.BugDiscoveryPhase),
			UpdatedAt:         timeToRFC3339(row.BugUpdatedAt),
		}
	}
	return item
}

func bugSeverityLabel(severity string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "blocker":
		return "P0"
	case "critical":
		return "P1"
	case "major":
		return "P2"
	case "minor":
		return "P3"
	case "trivial":
		return "P4"
	default:
		return strings.TrimSpace(severity)
	}
}

func stringPtrValue(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

func toDoc(d repo.WorkbenchDocRow) DocDTO {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = strings.TrimSpace(d.FileName)
	}
	if name == "" {
		name = strings.TrimSpace(d.Id)
	}
	fmtLabel := strings.TrimSpace(d.Format)
	fileName := strings.TrimSpace(d.FileName)
	if fmtLabel == "" {
		fmtLabel = formatFromFileName(fileName)
	}
	if fmtLabel == "" {
		_, gmFormat := generatedMaterialInfo(d.GeneratedMaterial)
		if fmtLabel == "" {
			fmtLabel = gmFormat
		}
	}
	if fmtLabel == "" {
		fmtLabel = "DOC"
	}
	doc := DocDTO{
		Id:            d.Id,
		ArtifactId:    d.ArtifactId,
		TaskId:        d.TaskId,
		Name:          name,
		FileName:      fileName,
		Format:        strings.ToUpper(fmtLabel),
		MimeType:      strings.TrimSpace(d.MimeType),
		PreviewSource: strings.TrimSpace(d.PreviewSource),
		UpdatedBy:     strings.TrimSpace(d.UpdatedBy),
		UpdatedByName: strings.TrimSpace(d.UpdatedByName),
		CreatedAt:     d.CreatedAt.UTC().Unix(),
	}
	if !d.UpdatedAt.IsZero() {
		doc.UpdatedAt = d.UpdatedAt.UTC().Unix()
	}
	return doc
}

func toDocWithFallback(d repo.WorkbenchDocRow, workItemUpdatedBy string, userNames map[string]string) DocDTO {
	doc := toDoc(d)
	if strings.TrimSpace(doc.UpdatedBy) != "" {
		return doc
	}
	userID := strings.TrimSpace(workItemUpdatedBy)
	if userID == "" {
		return doc
	}
	doc.UpdatedBy = userID
	if name := strings.TrimSpace(userNames[userID]); name != "" {
		doc.UpdatedByName = name
	}
	return doc
}

func taskResultTitle(raw string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &m); err == nil {
		if v, ok := m["summary"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return ""
	}
	return jsonScalar(raw)
}

func generatedMaterialInfo(raw string) (string, string) {
	var items []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &items); err != nil {
		return "", formatFromFileName(jsonScalar(raw))
	}
	for _, item := range items {
		name := firstJSONText(item, "title", "name", "fileName", "file_name", "filename")
		format := firstJSONText(item, "format", "type")
		if format == "" {
			format = formatFromFileName(name)
		}
		if name != "" || format != "" {
			return name, format
		}
	}
	return "", ""
}

func firstJSONText(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatFromFileName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, "."); i >= 0 && i < len(name)-1 {
		ext := strings.TrimSpace(name[i+1:])
		if len(ext) >= 1 && len(ext) <= 8 {
			return strings.ToUpper(ext)
		}
	}
	return ""
}

// jsonScalar 把 jsonb::text 的标量字符串解包：`"abc"` → abc；null/空 → ""。
// 非字符串标量（对象/数组）原样去空白返回，由调用方兜底。
func jsonScalar(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "null" {
		return ""
	}
	if len(s) >= 2 && strings.HasPrefix(s, "\"") && strings.HasSuffix(s, "\"") {
		var v string
		if err := json.Unmarshal([]byte(s), &v); err == nil {
			return v
		}
	}
	return s
}

func timeToRFC3339(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
