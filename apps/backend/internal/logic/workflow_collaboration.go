package logic

import (
	"errors"
	"gateai_aicp/apps/backend/internal/review"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
)

// Called only from WorkflowExecution's shared transaction, after the requirement
// row lock. Legacy quality review/Mongo confirmation and Limen are not invoked.
func (l *LifecycleAPILogic) readWorkflowCollaboration(requirementID string) (we.Values, error) {
	if l.svcCtx.RequirementTagRepo == nil {
		return nil, &we.Error{Status: 503, Code: "COLLABORATION_UNAVAILABLE", Message: "角色协同服务暂不可用"}
	}
	decisions, err := (&collaborationBusiness{ctx: l.ctx, svcCtx: l.svcCtx}).read(requirementID)
	if err != nil {
		return nil, err
	}
	ts := []any{}
	for _, value := range decisions.TsNotificationForms.Values {
		ts = append(ts, value)
	}
	return we.Values{"promotion": decisions.Promotion.Value, "tsNotificationForms": ts, "seoAcceptance": decisions.SeoAcceptance.Value, "riskAcceptance": decisions.RiskAcceptance.Value, "securityAcceptance": decisions.SecurityAcceptance.Value, "gatepayContractChange": decisions.GatepayContractChange.Value}, nil
}
func (l *LifecycleAPILogic) writeWorkflowCollaboration(requirementID string, values we.Values) error {
	decisions, err := we.CollaborationValues(values)
	if err != nil {
		return &we.Error{Status: 422, Code: "FORM_INVALID", Message: err.Error()}
	}
	if l.svcCtx.RequirementTagRepo == nil || l.svcCtx.TagRepo == nil || l.svcCtx.TagBusinessMappingModel == nil || l.svcCtx.BusinessLinkRepo == nil {
		return &we.Error{Status: 503, Code: "COLLABORATION_UNAVAILABLE", Message: "角色协同服务暂不可用"}
	}
	collaboration := &collaborationBusiness{ctx: l.ctx, svcCtx: l.svcCtx}
	if err = collaboration.writeCollaborationTags(requirementID, decisions, true); err != nil {
		if err == ErrRequirementTagDisabled {
			return &we.Error{Status: 422, Code: "COLLABORATION_TAG_DISABLED", Message: "当前业务线不支持所选协同标签"}
		}
		var domain *review.Error
		if errors.As(err, &domain) {
			return &we.Error{Status: domain.HTTPStatus, Code: domain.Code, Message: domain.Message}
		}
		return err
	}
	return collaboration.syncBusinessLines(requirementID)
}
