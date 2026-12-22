package review

const (
	TypeRequirementCollaborationAssessment = "REQUIREMENT_COLLABORATION_ASSESSMENT"
	CollaborationTitle                     = "角色协同确认"

	ExpertModeReqCheck         = "codrive_req_check"
	ExpertModeCollabNeedAssess = "codrive_collab_need_assess"

	CollaborationUnitsCollection  = "ai_collaboration_assessment_units"
	CollaborationRoundsCollection = "ai_collaboration_assessment_rounds"
	CollaborationSchemaVersion    = "collab-assessment-v1"

	CollaborationWaitingQualityReview = "waiting_quality_review"
	CollaborationWaitingAI            = "waiting_ai"
	CollaborationPendingConfirmation  = "pending_confirmation"
	CollaborationConfirmed            = "confirmed"
	CollaborationFailed               = "failed"
	CollaborationInvalidated          = "invalidated"
	CollaborationDeleted              = "deleted"

	CollaborationNotificationPending     = "pending"
	CollaborationNotificationSending     = "sending"
	CollaborationNotificationSucceeded   = "succeeded"
	CollaborationNotificationRetryWait   = "retry_wait"
	CollaborationNotificationFailedFinal = "failed_final"

	CollaborationRuleTSCustomerService = "ts_customer_service"
	CollaborationRuleTSGroupMessage    = "ts_group_message"

	CollaborationFieldPromotion = "promotion"
	CollaborationFieldTS        = "tsNotificationForms"
	CollaborationFieldSEO       = "seoAcceptance"
	CollaborationFieldRisk      = "riskAcceptance"
	CollaborationFieldSecurity  = "securityAcceptance"
	CollaborationFieldGatepay   = "gatepayContractChange"

	CollaborationValueYes             = "yes"
	CollaborationValueNo              = "no"
	CollaborationValuePending         = "pending"
	CollaborationValueNone            = "none"
	CollaborationValueGroupMessage    = "group_message"
	CollaborationValueAnnouncement    = "announcement"
	CollaborationValueHelpCenterDoc   = "help_center_doc"
	CollaborationValueSpecialTraining = "special_training"
	CollaborationValueNotInvolved     = "not_involved"
	CollaborationValueL0              = "l0"
	CollaborationValueL1              = "l1"
	CollaborationValueL2              = "l2"

	CollaborationTagPromo             = "promo"
	CollaborationTagSEO               = "seo_acceptance"
	CollaborationTagRisk              = "risk_acceptance"
	CollaborationTagSecurity          = "security_acceptance"
	CollaborationTagTSGroup           = "ts_group_message"
	CollaborationTagTSAnnouncement    = "ts_announcement"
	CollaborationTagTSHelpCenter      = "ts_help_center_doc"
	CollaborationTagTSSpecialTraining = "ts_special_training"
	CollaborationTagGatepayL0         = "gatepay_l0_no_impact"
	CollaborationTagGatepayL1         = "gatepay_l1_potential_impact"
	CollaborationTagGatepayL2         = "gatepay_l2_needs_change"
)

func CollaborationReviewExtra() ReviewExtra {
	return ReviewExtra{Review: WorkItemReviewMeta{
		ReviewType:     TypeRequirementCollaborationAssessment,
		SystemManaged:  true,
		DisplayInFlow:  true,
		FlowPosition:   "AFTER_PARENT_NODE",
		BlocksNextNode: false,
	}}
}
