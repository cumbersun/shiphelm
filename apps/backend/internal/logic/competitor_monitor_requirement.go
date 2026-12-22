package logic

import (
	"fmt"
	cm "gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
)

func (l *LifecycleAPILogic) CompetitorMonitorRequirementPrefill(ref cm.RequirementReference) (cm.RequirementPrefill, error) {
	if _, e := GetUserIDFromCtx(l.ctx); e != nil {
		return cm.RequirementPrefill{}, cm.ErrForbidden
	}
	if l.svcCtx.CompetitorMonitor == nil {
		return cm.RequirementPrefill{}, cm.ErrUnavailable
	}
	p, e := l.svcCtx.CompetitorMonitor.RequirementPrefill(l.ctx, ref)
	if e != nil {
		return p, e
	}
	if e = ensureCallerMayCreateInSpace(l.ctx, l.svcCtx, p.SpaceID); e != nil {
		return cm.RequirementPrefill{}, e
	}
	if p.ExistingRequirementID != "" {
		if e = l.EnsureRequirementReadable(p.ExistingRequirementID); e != nil {
			return cm.RequirementPrefill{}, cm.ErrForbidden
		}
	}
	return p, nil
}
func (l *LifecycleAPILogic) createRequirementWithCompetitorMonitor(req *types.LifecycleCreateRequirementRequest) (*types.LifecycleRequirement, error) {
	actor, e := GetUserIDFromCtx(l.ctx)
	if e != nil {
		return nil, cm.ErrForbidden
	}
	if req.FeedbackID != "" {
		return nil, fmt.Errorf("only one requirement source is allowed")
	}
	if l.svcCtx.CompetitorMonitor == nil {
		return nil, cm.ErrUnavailable
	}
	var id string
	e = l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		monitor := *tx.svcCtx.CompetitorMonitor
		monitor.DB = tx.svcCtx.DefaultDB
		link, e := monitor.CreateRequirementInTransaction(tx.ctx, cm.RequirementReference{DeliveryID: req.CompetitorMonitorSource.DeliveryID, ItemID: req.CompetitorMonitorSource.ItemID}, actor, func(space string) error { return ensureCallerMayCreateInSpace(tx.ctx, tx.svcCtx, space) }, func(spaceID string) (string, error) {
			if strings.TrimSpace(req.SpaceID) != "" && req.SpaceID != spaceID {
				return "", cm.ErrForbidden
			}
			project, e := tx.resolveRequirementProjectContext(req.ProjectID)
			if e != nil {
				return "", e
			}
			if project.SpaceID != spaceID {
				return "", cm.ErrForbidden
			}
			if e = tx.validateFeedbackRequirementBusinesses(spaceID, req); e != nil {
				return "", e
			}
			req.SpaceID = spaceID
			created, e := tx.createRequirementInTx(req, false)
			if e != nil {
				return "", e
			}
			if created.SpaceID != spaceID {
				return "", cm.ErrForbidden
			}
			return created.ID, nil
		})
		if e != nil {
			return e
		}
		id = link.RequirementID
		return tx.EnsureRequirementReadable(id)
	})
	if e != nil {
		return nil, e
	}
	return l.buildRequirementFromID(id)
}
