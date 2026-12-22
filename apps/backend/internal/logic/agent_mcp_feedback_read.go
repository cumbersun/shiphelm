package logic

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var agentFeedbackNumber = regexp.MustCompile(`(?i)^FB-([0-9]+)$`)

func normalizeAgentFeedbackNumber(ref string) (string, error) {
	match := agentFeedbackNumber.FindStringSubmatch(strings.TrimSpace(ref))
	if match == nil {
		return "", fmt.Errorf("%w: use feedback UUID or FB-number", ErrAgentValidation)
	}
	value, err := strconv.ParseUint(match[1], 10, 63)
	if err != nil || value == 0 {
		return "", ErrAgentValidation
	}
	return "FB-" + strconv.FormatUint(value, 10), nil
}
func (l *AgentMCPLogic) resolveAgentFeedbackRef(ref string) (string, error) {
	if id, err := uuid.Parse(strings.TrimSpace(ref)); err == nil && id != uuid.Nil {
		return id.String(), nil
	}
	number, err := normalizeAgentFeedbackNumber(ref)
	if err != nil {
		return "", err
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", fmt.Errorf("feedback database unavailable")
	}
	var id string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("feedback_tickets").Select("id").Where("feedback_no = ?", number).Limit(1).Scan(&id).Error; err != nil {
		return "", err
	}
	if id == "" {
		return "", ErrAgentRefNotFound
	}
	return id, nil
}
func (l *AgentMCPLogic) GetAgentFeedback(ref string) (map[string]any, error) {
	id, err := l.resolveAgentFeedbackRef(ref)
	if err != nil {
		return nil, err
	}
	detail, err := GetFeedbackDetail(l.ctx, l.svcCtx, id)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out["url"] = strings.TrimRight(l.svcCtx.ConfPtr().LarkNotify.BoardBaseURL, "/") + "/project-space/feedbacks?spaceId=" + url.QueryEscape(fmt.Sprint(out["spaceId"])) + "&feedbackId=" + url.QueryEscape(id)
	return out, nil
}

type AgentFeedbackListRequest struct {
	SpaceID          string           `json:"space_id"`
	SpaceIDs         []string         `json:"space_ids"`
	AllVisibleSpaces bool             `json:"all_visible_spaces"`
	Keyword          string           `json:"keyword"`
	Filter           *QueryFilterNode `json:"filter"`
	Page             int              `json:"page"`
	Limit            int              `json:"limit"`
	Cursor           string           `json:"cursor"`
}

func (l *AgentMCPLogic) ListAgentFeedbacks(r *AgentFeedbackListRequest) (map[string]any, error) {
	if r == nil || r.Page < 0 || r.Limit < 0 || r.Limit > 100 || len(r.Keyword) > 1000 {
		return nil, ErrAgentValidation
	}
	if r.Page == 0 {
		r.Page = 1
	}
	if r.Limit == 0 {
		r.Limit = 10
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	scope, err := l.normalizeMissionList(&AgentMissionListRequest{SpaceID: r.SpaceID, SpaceIDs: r.SpaceIDs, AllVisibleSpaces: r.AllVisibleSpaces}, now)
	if err != nil {
		return nil, err
	}
	q := &QuerySearchRequest{Entity: "feedback", SpaceID: scope.SpaceID, SpaceIDs: scope.SpaceIDs, Page: r.Page, PageSize: r.Limit, Cursor: r.Cursor, Sort: []QuerySort{{Key: "updated_at", Direction: "desc"}}}
	if r.Filter != nil {
		count := 0
		if err := validateMissionFilter(*r.Filter, 0, &count); err != nil {
			return nil, err
		}
		q.Filter = *r.Filter
	}
	if strings.TrimSpace(r.Keyword) != "" {
		q.Filter = missionAnd(q.Filter, missionLeaf("title", "contains", strings.TrimSpace(r.Keyword)))
	}
	result, err := NewSearchQueryLogic(l.ctx, l.svcCtx).Search(q)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": result.Items, "total": result.Pagination.Total, "page": r.Page, "limit": r.Limit, "has_more": result.Pagination.HasMore, "next_cursor": result.Pagination.NextCursor, "scope": missionDrillDown(q), "dicts": result.Dicts}, nil
}
