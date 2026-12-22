package logic

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/pkg/richtext"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

type agentMissionMemberChange struct {
	Operation  string   `json:"operation"`
	MemberType string   `json:"member_type"`
	UserIDs    []string `json:"user_ids"`
}
type agentMissionBusinessChange struct {
	Operation   string   `json:"operation"`
	BusinessIDs []string `json:"business_ids"`
}
type agentMissionFields struct {
	DescriptionFormat            string                       `json:"description_format"`
	SpaceID                      *string                      `json:"space_id"`
	Title                        *string                      `json:"title"`
	Description                  *string                      `json:"description"`
	Priority                     *string                      `json:"priority"`
	Status                       *string                      `json:"status"`
	AssigneeUserID               *string                      `json:"assignee_user_id"`
	LeadBusinessID               *string                      `json:"lead_business_id"`
	IterationID                  *string                      `json:"iteration_id"`
	EstimateDays                 json.RawMessage              `json:"estimate_days"`
	PlannedStartAt               types.NullableString         `json:"planned_start_at"`
	PlannedEndAt                 types.NullableString         `json:"planned_end_at"`
	MemberChanges                []agentMissionMemberChange   `json:"member_changes"`
	CollaborationBusinessChanges []agentMissionBusinessChange `json:"collaboration_business_changes"`
}

func agentMissionUUID(raw string) bool {
	id, err := uuid.Parse(raw)
	return err == nil && id != uuid.Nil
}
func agentMissionDate(value *string) string {
	if value == nil {
		return ""
	}
	if len(*value) >= 10 {
		return (*value)[:10]
	}
	return *value
}

// prepareAgentMissionPatch merges only explicit fields. It does not read defaults from model guesses.
func prepareAgentMissionPatch(f agentMissionFields, current *types.MissionData, actor string, bodyOptions ...richtext.Options) (types.PatchMissionRequest, bool, error) {
	bad := func(reason string) (types.PatchMissionRequest, bool, error) {
		return types.PatchMissionRequest{}, false, fmt.Errorf("%w: %s", ErrAgentValidation, reason)
	}
	p := types.PatchMissionRequest{Title: f.Title, Description: f.Description, Priority: f.Priority, Status: f.Status, IterationID: f.IterationID, PlannedStartAt: f.PlannedStartAt, PlannedEndAt: f.PlannedEndAt}
	if f.DescriptionFormat != "" && f.Description == nil {
		return bad("description_format requires description")
	}
	if f.Description != nil {
		body, err := richtext.Normalize(*f.Description, f.DescriptionFormat, bodyOptions...)
		if err != nil {
			return bad(err.Error())
		}
		p.Description = &body
	}
	creating := current == nil
	if f.Title != nil {
		title := strings.TrimSpace(*f.Title)
		p.Title = &title
		if title == "" || utf8.RuneCountInString(title) > 100 {
			return bad("title must contain 1..100 characters")
		}
	} else if creating {
		return bad("title is required")
	}
	if f.Priority != nil && !missionPrioritySet[*f.Priority] {
		return bad("invalid priority")
	}
	if f.Status != nil {
		if creating || !missionStatusSet[*f.Status] {
			return bad("status is update-only and must be pending/in_progress/completed")
		}
		if current.Status == *f.Status {
			p.Status = nil
		}
		if current.Status == "completed" && *f.Status != "completed" {
			return bad("completed mission cannot be reopened")
		}
	}
	if f.AssigneeUserID != nil && !agentMissionUUID(*f.AssigneeUserID) {
		return bad("assignee_user_id must be a user UUID")
	}
	if f.LeadBusinessID != nil && !agentMissionUUID(*f.LeadBusinessID) {
		return bad("lead_business_id must be a UUID")
	}
	if creating && f.LeadBusinessID == nil {
		return bad("lead_business_id is required")
	}
	if f.IterationID != nil && *f.IterationID != "" && !agentMissionUUID(*f.IterationID) {
		return bad("iteration_id must be a UUID or empty")
	}
	if !creating && f.SpaceID != nil {
		return bad("mission cannot move spaces")
	}
	if len(f.MemberChanges) > 100 || len(f.CollaborationBusinessChanges) > 100 {
		return bad("too many member/business changes")
	}
	lead := ""
	businesses := []types.MissionBusinessInput{}
	members := []types.MissionMemberInput{}
	if current != nil {
		for _, b := range current.Businesses {
			businesses = append(businesses, types.MissionBusinessInput{BusinessID: b.BusinessID, BusinessType: b.BusinessType})
			if b.BusinessType == "LEAD" {
				lead = b.BusinessID
			}
		}
		for _, m := range current.Members {
			members = append(members, types.MissionMemberInput{UserID: m.UserID, MemberType: m.MemberType})
		}
	}
	if creating || f.LeadBusinessID != nil || f.CollaborationBusinessChanges != nil {
		if f.LeadBusinessID != nil {
			if !creating && lead != *f.LeadBusinessID && f.IterationID == nil {
				empty := ""
				p.IterationID = &empty
			}
			lead = *f.LeadBusinessID
		}
		ids := []string{}
		for _, b := range businesses {
			if b.BusinessType == "COLLABORATION" {
				ids = append(ids, b.BusinessID)
			}
		}
		for _, change := range f.CollaborationBusinessChanges {
			var err error
			ids, err = applyAgentMissionIDs(ids, change.Operation, change.BusinessIDs)
			if err != nil {
				return bad(err.Error())
			}
		}
		businesses = []types.MissionBusinessInput{{BusinessID: lead, BusinessType: "LEAD"}}
		for _, id := range ids {
			if id != lead {
				businesses = append(businesses, types.MissionBusinessInput{BusinessID: id, BusinessType: "COLLABORATION"})
			}
		}
		p.Businesses = &businesses
	}
	if creating || f.AssigneeUserID != nil || f.MemberChanges != nil {
		if creating && f.AssigneeUserID == nil {
			if !agentMissionUUID(actor) {
				return bad("authenticated user is required")
			}
			f.AssigneeUserID = &actor
		}
		if f.AssigneeUserID != nil {
			next := []types.MissionMemberInput{{UserID: *f.AssigneeUserID, MemberType: "OWNER"}}
			for _, m := range members {
				if m.MemberType != "OWNER" {
					next = append(next, m)
				}
			}
			members = next
		}
		for _, change := range f.MemberChanges {
			if change.MemberType != "PARTICIPANT" && change.MemberType != "WATCHER" {
				return bad("member_type must be PARTICIPANT or WATCHER")
			}
			ids := []string{}
			next := []types.MissionMemberInput{}
			for _, m := range members {
				if m.MemberType == change.MemberType {
					ids = append(ids, m.UserID)
				} else {
					next = append(next, m)
				}
			}
			ids, err := applyAgentMissionIDs(ids, change.Operation, change.UserIDs)
			if err != nil {
				return bad(err.Error())
			}
			for _, id := range ids {
				next = append(next, types.MissionMemberInput{UserID: id, MemberType: change.MemberType})
			}
			members = next
		}
		p.Members = &members
	}
	start, end := "", ""
	var estimate *float64
	if current != nil {
		start = agentMissionDate(current.PlannedStartAt)
		end = agentMissionDate(current.PlannedEndAt)
		estimate = current.EstimateDays
	}
	for _, field := range []struct {
		input types.NullableString
		value *string
	}{{f.PlannedStartAt, &start}, {f.PlannedEndAt, &end}} {
		if !field.input.Set {
			continue
		}
		if field.input.Null {
			*field.value = ""
			continue
		}
		if _, err := time.Parse(types.TimeFormatDate, field.input.Value); err != nil {
			return bad("schedule must use valid YYYY-MM-DD dates")
		}
		*field.value = field.input.Value
	}
	if (start == "") != (end == "") || (start != "" && start > end) {
		return bad("schedule requires both dates and end >= start")
	}
	clearEstimate := len(f.EstimateDays) > 0 && string(f.EstimateDays) == "null"
	if len(f.EstimateDays) > 0 && !clearEstimate {
		var value float64
		if json.Unmarshal(f.EstimateDays, &value) != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || math.Abs(value*10-math.Round(value*10)) > 1e-7 {
			return bad("estimate_days must be nonnegative with 0.1 precision")
		}
		p.EstimateDays = &value
	} else if !clearEstimate && estimate == nil && start != "" && (creating || f.PlannedStartAt.Set || f.PlannedEndAt.Set) {
		a, _ := time.Parse(types.TimeFormatDate, start)
		b, _ := time.Parse(types.TimeFormatDate, end)
		value := b.Sub(a).Hours()/24 + 1
		p.EstimateDays = &value
	}
	return p, clearEstimate, nil
}

func applyAgentMissionIDs(current []string, operation string, incoming []string) ([]string, error) {
	if operation != "add" && operation != "remove" && operation != "replace" {
		return nil, fmt.Errorf("operation must be add/remove/replace")
	}
	if len(incoming) > 100 {
		return nil, fmt.Errorf("too many IDs")
	}
	change := map[string]bool{}
	for _, id := range incoming {
		if !agentMissionUUID(id) {
			return nil, fmt.Errorf("member/business ID must be UUID")
		}
		change[id] = true
	}
	result := []string{}
	seen := map[string]bool{}
	if operation != "replace" {
		for _, id := range current {
			if operation == "remove" && change[id] {
				continue
			}
			if !seen[id] {
				result = append(result, id)
				seen[id] = true
			}
		}
	}
	if operation != "remove" {
		for _, id := range incoming {
			if !seen[id] {
				result = append(result, id)
				seen[id] = true
			}
		}
	}
	return result, nil
}

func (l *AgentMCPLogic) missionBodyOptions() richtext.Options {
	out := richtext.Options{}
	if l == nil || l.svcCtx == nil {
		return out
	}
	if l.lifecycle == nil || l.svcCtx.ConfPtr() == nil {
		return out
	}
	// Use the native upload URL builders, including their configured defaults.
	// The S3 endpoint (ImageBed.BaseURL) is not necessarily the public image URL.
	for _, imageBed := range []bool{true, false} {
		raw, err := l.lifecycle.buildProjectMaterialPublicURLForUploader(imageBed, "asset")
		if err != nil {
			continue
		}
		u, err := url.Parse(raw)
		if err == nil && u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" {
			out.AllowedImageHosts = append(out.AllowedImageHosts, u.Hostname())
		}
	}
	return out
}
