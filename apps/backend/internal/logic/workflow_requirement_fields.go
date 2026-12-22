package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"time"
)

func workflowRequirementPatch(values we.Values) (*types.LifecyclePatchRequirementRequest, []string, error) {
	patch := map[string]any{}
	var followers []string
	for key, value := range values {
		writer, ok := fieldwriter.WorkflowLookup("requirement", key)
		if !ok {
			return nil, nil, fmt.Errorf("unsupported requirement field: %s", key)
		}
		if err := fieldwriter.ValidateValue(writer, value); err != nil {
			return nil, nil, err
		}
		if key == "follower_user_ids" {
			raw, _ := json.Marshal(value)
			if err := json.Unmarshal(raw, &followers); err != nil {
				return nil, nil, err
			}
		} else {
			patch[writer.UpdateKey] = value
		}
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, nil, err
	}
	var req types.LifecyclePatchRequirementRequest
	if err = json.Unmarshal(raw, &req); err != nil {
		return nil, nil, err
	}
	req.PreserveBusinessOnProjectMove = true
	return &req, followers, nil
}

func (l *LifecycleAPILogic) readWorkflowRequirementValues(row *model.Requirements) (we.Values, error) {
	date := ""
	if row.ExpectedReleaseAt.Valid {
		date = row.ExpectedReleaseAt.Time.Format("2006-01-02")
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return nil, err
	}
	proposer := ""
	if extra.ActualProposer != nil {
		proposer = *extra.ActualProposer
	}
	businesses := []string{}
	if l.svcCtx.BusinessLinkRepo != nil {
		ids, err := l.svcCtx.BusinessLinkRepo.GetRequirementBusinessIDs(l.ctx, row.Id)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if id != row.LeadBusinessId.String {
				businesses = append(businesses, id)
			}
		}
	}
	followers := []string{}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_participants rp").Joins("JOIN users u ON u.id = rp.user_id AND u.deleted_at IS NULL").Where("rp.requirement_id = ? AND rp.deleted_at IS NULL AND UPPER(rp.member_type) = 'WATCHER'", row.Id).Order("rp.sort_order, rp.user_id").Pluck("rp.user_id", &followers).Error; err != nil {
		return nil, err
	}
	values := we.Values{"title": row.Title, "description": row.Description, "priority": row.Priority, "summary": row.Summary.String, "requires_translation": row.RequiresTranslation, "expected_release_at": date,
		"info_review_complexity": row.InfoReviewComplexity.String, "info_review_requirement_type": row.InfoReviewRequirementType.String, "info_review_client_types": append([]string{}, row.InfoReviewClientTypes...), "info_review_sites": append([]string{}, row.InfoReviewSites...), "project_id": row.ProjectId.String, "lead_business_id": row.LeadBusinessId.String, "iteration_id": row.IterationId.String, "collaboration_business_ids": businesses, "actual_proposer": proposer, "follower_user_ids": followers}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	var result we.Values
	err = json.Unmarshal(raw, &result)
	return result, err
}

func (l *LifecycleAPILogic) writeWorkflowRequirementValues(requirementID, actorID string, values we.Values) error {
	req, followers, err := workflowRequirementPatch(values)
	if err != nil {
		return err
	}
	// Watchers have their own role-preserving writer; never replace Members.
	if followers != nil {
		for _, id := range followers {
			var count int64
			if err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").Where("id = ? AND deleted_at IS NULL", id).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return fmt.Errorf("关注人不存在：%s", id)
			}
			if _, err = resolveReviewFollowerRoleID(l.ctx, l.svcCtx.DefaultDB, requirementID, id); err != nil {
				return err
			}
		}
	}
	if len(values) > 0 && !(len(values) == 1 && followers != nil) {
		if _, err = l.patchRequirementInTx(requirementID, req); err != nil {
			return err
		}
	}
	if followers != nil {
		return replaceRequirementReviewFollowers(l.ctx, l.svcCtx.DefaultDB, requirementID, followers, time.Now().UTC(), actorID)
	}
	return nil
}
