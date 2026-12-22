package logic

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

type agentWorkbenchCursor struct {
	Fingerprint string `json:"fingerprint"`
	Stage       int    `json:"stage"`
	After       string `json:"after,omitempty"`
}

func agentWorkbenchFingerprint(user string, req *types.AgentWorkbenchBoardRequest, day ...string) string {
	resources := append([]string(nil), req.ResourceTypes...)
	sort.Strings(resources)
	// Restart cursors issued before flat paging; expanded siblings may already
	// have crossed their old anchor and cannot be resumed without repetitions.
	b, _ := json.Marshal([]any{"v4", user, req.Status, resources, day})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func encodeAgentWorkbenchCursor(c agentWorkbenchCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}
func decodeAgentWorkbenchCursor(raw, key string) (agentWorkbenchCursor, error) {
	c := agentWorkbenchCursor{Fingerprint: key}
	if raw == "" {
		return c, nil
	}
	b, e := base64.RawURLEncoding.DecodeString(raw)
	if e != nil || len(b) > 8192 || json.Unmarshal(b, &c) != nil || c.Fingerprint != key || c.Stage < 0 || c.Stage > 2 {
		return c, ErrContextCursorInvalid
	}
	return c, nil
}

type agentBugPageStore interface {
	FindBoardBugsPage(context.Context, string, time.Time, string, string, int) ([]repo.WorkbenchBoardRow, int64, error)
}

func (l *AgentMCPLogic) queryTypedWorkbench(user string, req *types.AgentWorkbenchBoardRequest) (*types.AgentWorkbenchBoardResponse, error) {
	selected := map[string]bool{}
	for _, kind := range req.ResourceTypes {
		if kind != "work_item" && kind != "mission" && kind != "bug" || selected[kind] {
			return nil, ErrAgentValidation
		}
		selected[kind] = true
	}
	kinds := []string{}
	for _, kind := range []string{"work_item", "mission", "bug"} {
		if selected[kind] {
			kinds = append(kinds, kind)
		}
	}
	statuses := []string{"pending", "in_progress", "pending_review", "completed"}
	if req.Status != "" {
		if !agentWorkbenchContains(statuses, req.Status) {
			return nil, ErrAgentValidation
		}
		statuses = []string{req.Status}
	} else if req.Cursor != "" {
		return nil, ErrContextCursorInvalid
	}
	out := &types.AgentWorkbenchBoardResponse{Columns: []types.AgentWorkbenchColumn{}, GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	for _, status := range statuses {
		request := *req
		request.Status = status
		column, err := l.queryTypedWorkbenchColumn(user, &request, kinds)
		if err != nil {
			return nil, err
		}
		out.Columns = append(out.Columns, column)
	}
	l.fillAgentWorkbenchBoardNos(out.Columns)
	for ci := range out.Columns {
		for ri := range out.Columns[ci].Rows {
			r := &out.Columns[ci].Rows[ri]
			if r.EntityType == "work_item" {
				r.EntityNo = r.WorkItemNo
			}
		}
	}
	return out, nil
}
func agentWorkbenchContains(values []string, s string) bool {
	for _, v := range values {
		if v == s {
			return true
		}
	}
	return false
}
func (l *AgentMCPLogic) queryTypedWorkbenchColumn(user string, req *types.AgentWorkbenchBoardRequest, kinds []string) (types.AgentWorkbenchColumn, error) {
	col := types.AgentWorkbenchColumn{Status: req.Status, StatusLabel: agentBoardColumnLabel(req.Status), Rows: []types.AgentWorkbenchRow{}, ResourceCounts: map[string]int64{}}
	now := time.Now().In(missionStatsZone)
	if l.now != nil {
		now = l.now().In(missionStatsZone)
	}
	key := agentWorkbenchFingerprint(user, req, now.Format("2006-01-02"))
	cursor, err := decodeAgentWorkbenchCursor(req.Cursor, key)
	if err != nil || cursor.Stage >= len(kinds) {
		return col, ErrContextCursorInvalid
	}
	size := agentPageSize(req.PageSize, agentWorkbenchDefaultPageSize, agentWorkbenchMaxPageSize)
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, missionStatsZone).AddDate(0, 0, -6)
	for index, kind := range kinds {
		active := cursor.Stage == index
		room := size - len(col.Rows)
		limit := room
		if limit < 1 {
			limit = 1
		}
		after := ""
		if active {
			after = cursor.After
		}
		rows := []types.AgentWorkbenchRow{}
		next := ""
		var total int64
		switch kind {
		case "work_item":
			page, e := workbench.NewBoardService(l.svcCtx.WorkbenchBoardRepo).WithBugs(nil).WithFlatPages().QueryColumnPage(l.ctx, user, workbench.BoardStatus(req.Status), after, limit)
			if e != nil {
				return col, agentWorkbenchError(e)
			}
			shaped := shapeAgentWorkbenchColumn(page.Column)
			rows = shaped.Rows
			next = shaped.NextCursor
			total = int64(shaped.Count)
		case "mission":
			if l.svcCtx.MissionsModel == nil {
				return col, fmt.Errorf("mission model unavailable")
			}
			data, count, e := l.svcCtx.MissionsModel.FindBoardMissionsPage(l.ctx, user, since, req.Status, after, limit+1)
			if e != nil {
				return col, e
			}
			total = count
			if len(data) > limit {
				data = data[:limit]
				next = data[len(data)-1].ID
			}
			for _, m := range data {
				row := types.AgentWorkbenchRow{Kind: "mission", EntityType: "mission", EntityID: m.ID, EntityNo: formatBoardMissionNumber(m.MissionNo), MissionID: m.ID, MissionNo: formatBoardMissionNumber(m.MissionNo), Title: m.Title, Priority: m.Priority, Status: req.Status, StatusLabel: agentBoardColumnLabel(req.Status), HasMaterials: m.HasMaterials, UpdatedAt: m.UpdatedAt.UTC().Format(time.RFC3339Nano), Assignee: agentUserRef(m.AssigneeUserID, m.AssigneeName)}
				if m.PlannedStartAt != nil {
					row.PlannedStart = m.PlannedStartAt.UTC().Format("2006-01-02")
				}
				if m.PlannedEndAt != nil {
					row.PlannedEnd = m.PlannedEndAt.UTC().Format("2006-01-02")
					row.OverdueHint = req.Status != "completed" && row.PlannedEnd < now.Format("2006-01-02")
				}
				row.SpaceID = m.SpaceID
				row.URL = strings.TrimRight(l.svcCtx.ConfPtr().LarkNotify.BoardBaseURL, "/") + "/project-space/tasks?spaceId=" + url.QueryEscape(m.SpaceID) + "&independentTask=" + url.QueryEscape(m.ID)
				rows = append(rows, row)
			}
		case "bug":
			store, ok := l.svcCtx.WorkbenchBoardRepo.(agentBugPageStore)
			if !ok {
				return col, fmt.Errorf("bug board pagination unavailable")
			}
			data, count, e := store.FindBoardBugsPage(l.ctx, user, since, req.Status, after, limit+1)
			if e != nil {
				return col, e
			}
			total = count
			if len(data) > limit {
				data = data[:limit]
				next = data[len(data)-1].ID
			}
			for _, b := range data {
				row := types.AgentWorkbenchRow{Kind: "bug", EntityType: "bug", EntityID: b.ID, BugID: b.ID, EntityNo: agentWorkbenchString(b.BugNo), BugNo: agentWorkbenchString(b.BugNo), Title: b.Title, Status: req.Status, StatusLabel: agentBoardColumnLabel(req.Status), Severity: agentWorkbenchString(b.BugSeverity), SeverityLabel: agentBugSeverityLabel(agentWorkbenchString(b.BugSeverity)), Assignee: agentUserRef(agentWorkbenchString(b.AssigneeUserID), agentWorkbenchString(b.AssigneeName)), UpdatedAt: b.UpdatedAt.UTC().Format(time.RFC3339Nano)}
				row.SpaceID = b.SpaceID
				row.URL = strings.TrimRight(l.svcCtx.ConfPtr().LarkNotify.BoardBaseURL, "/") + "/project-space/bugs?spaceId=" + url.QueryEscape(b.SpaceID) + "&bugId=" + url.QueryEscape(b.ID)
				rows = append(rows, row)
			}
		}
		col.ResourceCounts[kind] = total
		col.Count += int(total)
		if active && room > 0 {
			col.Rows = append(col.Rows, rows...)
			if next != "" {
				cursor.After = next
			} else {
				cursor.Stage++
				cursor.After = ""
			}
		} else if active && total == 0 {
			cursor.Stage++
			cursor.After = ""
		}
	}
	if cursor.Stage < len(kinds) {
		col.NextCursor = encodeAgentWorkbenchCursor(cursor)
	}
	return col, nil
}
func formatBoardMissionNumber(no string) string {
	if strings.HasPrefix(strings.ToUpper(no), "MIS-") {
		return no
	}
	return "MIS-" + fmt.Sprintf("%04s", no)
}
func agentWorkbenchString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
