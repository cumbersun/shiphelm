package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/types"
	"time"
)

type AgentReleaseQueryRequest struct {
	Mode        string   `json:"mode"`
	Date        string   `json:"date"`
	SpaceIDs    []string `json:"space_ids"`
	BusinessIDs []string `json:"business_ids"`
	ClientType  string   `json:"client_type"`
	Keyword     string   `json:"keyword"`
	Page        int      `json:"page"`
	PageSize    int      `json:"page_size"`
}

func (l *AgentMCPLogic) QueryAgentReleases(r *AgentReleaseQueryRequest) (any, error) {
	if r == nil {
		return nil, ErrAgentValidation
	}
	if r.Mode == "" {
		r.Mode = "overview"
	}
	if r.Mode != "overview" && r.Mode != "day" && r.Mode != "anomalies" {
		return nil, ErrAgentValidation
	}
	if r.Page < 0 || r.PageSize < 0 || r.PageSize > 20 || len(r.Keyword) > 1000 || len(r.SpaceIDs) > 100 || len(r.BusinessIDs) > 100 {
		return nil, ErrAgentValidation
	}
	if r.Mode == "day" {
		if _, err := time.Parse("2006-01-02", r.Date); err != nil {
			return nil, fmt.Errorf("%w: day mode requires YYYY-MM-DD", ErrAgentValidation)
		}
	} else if r.Date != "" {
		return nil, fmt.Errorf("%w: date only applies to day mode", ErrAgentValidation)
	}
	if !agentWorkbenchContains([]string{"", "APP", "WEB", "H5", "BE"}, r.ClientType) {
		return nil, ErrAgentValidation
	}
	for _, id := range append(append([]string{}, r.SpaceIDs...), r.BusinessIDs...) {
		if !agentMissionUUID(id) {
			return nil, ErrAgentValidation
		}
	}
	if len(r.SpaceIDs) == 0 {
		if space := pipedSpaceIDForRead(l.ctx); space != "" {
			r.SpaceIDs = []string{space}
		}
	}
	if r.Page == 0 {
		r.Page = 1
	}
	if r.PageSize == 0 {
		r.PageSize = 20
	}
	filters := types.ReleaseDashboardFilters{SpaceIDs: r.SpaceIDs, BusinessIDs: append([]string{}, r.BusinessIDs...), ClientType: r.ClientType, Keyword: r.Keyword}
	service := NewReleaseDashboardLogic(l.ctx, l.svcCtx)
	if l.now != nil {
		service.now = l.now
	}
	if r.Mode == "day" {
		window := BuildReleaseDashboardWindow(service.now())
		if r.Date < window.StartDate || r.Date > window.EndDate {
			return nil, fmt.Errorf("%w: date must lie in dashboard window %s..%s", ErrAgentValidation, window.StartDate, window.EndDate)
		}
	}
	var result any
	var err error
	switch r.Mode {
	case "overview":
		result, err = service.GetDashboard(filters, r.Page)
	case "day":
		result, err = service.GetDay(filters, r.Date, r.Page, r.PageSize)
	default:
		result, err = service.GetAnomalies(filters, r.Page, r.PageSize)
	}
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out["as_of"] = service.now().UTC().Format(time.RFC3339Nano)
	out["date_basis"] = "releasedDate and plannedReleaseAt are the same planned release date (r.released_date), not actual publication; use requirement released_at for actual publication"
	return out, nil
}
