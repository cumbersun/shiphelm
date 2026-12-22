package logic

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

func strptr(v string) *string { return &v }

func sampleCollaborationView() *review.CollaborationAssessmentViewResponse {
	promo := review.CollaborationTagPromo
	return &review.CollaborationAssessmentViewResponse{
		WorkItemID:    "wi-1",
		RequirementID: "req-1",
		Status:        review.CollaborationPendingConfirmation,
		QualityReview: review.CollaborationQualityRef{Status: review.QualityPassed, WorkItemID: "wi-q"},
		Source: review.CollaborationSourceRef{
			ArtifactID: "art-1", ArtifactChecksum: "sum-1", ContentHash: "hash-1",
		},
		CurrentCycle: &review.CollaborationCurrentCycle{
			CycleID: "cyc-1", RoundID: "rnd-1", RoundNo: 2, Status: "completed",
		},
		AIPrediction: &review.CollaborationAIPredictionView{Decisions: review.CollaborationAIDecisions{
			Promotion:             review.CollaborationDecisionItem{Value: review.CollaborationValueYes, TagCode: &promo, Reason: "有对外宣发"},
			TsNotificationForms:   review.CollaborationTSDecision{Values: []string{review.CollaborationValueNone}},
			SeoAcceptance:         review.CollaborationDecisionItem{Value: review.CollaborationValueNo},
			RiskAcceptance:        review.CollaborationDecisionItem{Value: review.CollaborationValuePending},
			SecurityAcceptance:    review.CollaborationDecisionItem{Value: review.CollaborationValueNo},
			GatepayContractChange: review.CollaborationDecisionItem{Value: review.CollaborationValueNotInvolved},
		}},
		Permissions: review.CollaborationPermissions{CanConfirm: true, CanEdit: true},
	}
}

// 句柄的存在理由：人工确认接口要 cycle/round/产物 id 与两个校验和五个值，
// 模型一个都猜不出。原样编进去、原样解出来，中间不许丢字段。
func TestConfirmHandleRoundTrip(t *testing.T) {
	handle := encodeAgentConfirmHandle(sampleCollaborationView())
	if handle == "" {
		t.Fatal("有 current_cycle 时必须能出句柄")
	}
	payload, err := decodeAgentConfirmHandle(handle)
	if err != nil {
		t.Fatalf("自己编的句柄自己解不开：%v", err)
	}
	if payload.C != "cyc-1" || payload.R != "rnd-1" || payload.A != "art-1" || payload.K != "sum-1" || payload.H != "hash-1" {
		t.Fatalf("句柄掉了字段：%+v", payload)
	}
}

// 反证：没有当前周期就给不出句柄，而空句柄必须被拒。
// 否则 guard 五字段会以空串送进人工校验——那等于绕过这道锁。
func TestConfirmHandleRefusesEmptyAndForeignValues(t *testing.T) {
	if got := encodeAgentConfirmHandle(&review.CollaborationAssessmentViewResponse{}); got != "" {
		t.Fatalf("没有周期却编出了句柄：%q", got)
	}
	for name, handle := range map[string]string{
		"空":        "",
		"填了工作项 id": "wi-1",
		"填了周期 id":  "cyc-1",
		"前缀对但内容坏":  agentConfirmHandlePrefix + "!!!not-base64!!!",
	} {
		if _, err := decodeAgentConfirmHandle(handle); err == nil {
			t.Fatalf("%s：应当被拒", name)
		} else if !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("%s：应归为参数错：%v", name, err)
		} else if !strings.Contains(err.Error(), "codrive.review.get") {
			t.Fatalf("%s：没告诉模型去哪拿新句柄：%v", name, err)
		}
	}
}

// 预测允许 pending，确认不允许。读的时候就得把这几项点名，
// 不然模型照抄 ai_prediction，必吃 COLLABORATION_DECISIONS_INVALID 再盲目重试。
func TestNeedsDecisionNamesWhatTheAICouldNotDecide(t *testing.T) {
	decisions := sampleCollaborationView().AIPrediction.Decisions
	got := agentCollaborationNeedsDecision(decisions)
	if len(got) != 1 || got[0] != "risk_acceptance" {
		t.Fatalf("只有 risk_acceptance 是 pending，却报了 %v", got)
	}
	decisions.TsNotificationForms.Values = nil
	decisions.GatepayContractChange.Value = ""
	got = agentCollaborationNeedsDecision(decisions)
	if strings.Join(got, ",") != "risk_acceptance,gatepay_contract_change,ts_notification_forms" {
		t.Fatalf("空值也要算进去：%v", got)
	}
	// 全部有结论时必须是空列表而不是 nil——契约里它是数组。
	full := sampleCollaborationView().AIPrediction.Decisions
	full.RiskAcceptance.Value = review.CollaborationValueNo
	if got := agentCollaborationNeedsDecision(full); got == nil || len(got) != 0 {
		t.Fatalf("没有待定项时应当是空数组：%#v", got)
	}
}

// 确认是"在 AI 预测上打补丁"，不是全量重填：没给的项必须原样沿用。
func TestDecisionPatchOverridesOnlyWhatWasGiven(t *testing.T) {
	base := sampleCollaborationView().AIPrediction.Decisions
	values := agentCollaborationDecisionValues(base, &types.AgentCollaborationDecisionPatch{
		RiskAcceptance: strptr(review.CollaborationValueYes),
	})
	if values.RiskAcceptance != review.CollaborationValueYes {
		t.Fatalf("改动没生效：%+v", values)
	}
	if values.Promotion != review.CollaborationValueYes || values.SeoAcceptance != review.CollaborationValueNo ||
		values.SecurityAcceptance != review.CollaborationValueNo ||
		values.GatepayContractChange != review.CollaborationValueNotInvolved {
		t.Fatalf("没给的项被动了：%+v", values)
	}
	if len(values.TsNotificationForms) != 1 || values.TsNotificationForms[0] != review.CollaborationValueNone {
		t.Fatalf("多选项没给也被动了：%+v", values.TsNotificationForms)
	}
	// 补丁为空 = 原样确认 AI 预测。
	if plain := agentCollaborationDecisionValues(base, nil); plain.Promotion != values.Promotion {
		t.Fatalf("空补丁改变了取值：%+v", plain)
	}
	// 多选项是整体替换，不是追加——页面上就是重新勾一遍。
	multi := agentCollaborationDecisionValues(base, &types.AgentCollaborationDecisionPatch{
		TsNotificationForms: &[]string{review.CollaborationValueAnnouncement, review.CollaborationValueGroupMessage},
	})
	if len(multi.TsNotificationForms) != 2 {
		t.Fatalf("多选项应当整体替换：%+v", multi.TsNotificationForms)
	}
	// 反证：不能把原来的 none 留着——none 与其它值互斥，留着会被人工校验判成 409。
	for _, form := range multi.TsNotificationForms {
		if form == review.CollaborationValueNone {
			t.Fatalf("旧值被追加进来了：%+v", multi.TsNotificationForms)
		}
	}
}

// 合并后还剩 pending 的，要在进人工校验之前就点名说清"这是 AI 没定、你得自己定"。
func TestPendingFieldsBlockConfirmWithAReadableReason(t *testing.T) {
	base := sampleCollaborationView().AIPrediction.Decisions
	if got := agentCollaborationPendingFields(agentCollaborationDecisionValues(base, nil)); len(got) != 1 {
		t.Fatalf("risk_acceptance 还是 pending，应当被拦：%v", got)
	}
	filled := agentCollaborationDecisionValues(base, &types.AgentCollaborationDecisionPatch{
		RiskAcceptance: strptr(review.CollaborationValueNo),
	})
	if got := agentCollaborationPendingFields(filled); len(got) != 0 {
		t.Fatalf("补齐后不该再拦：%v", got)
	}
}

func TestShapeCollaborationReviewCarriesWhatTheModelNeeds(t *testing.T) {
	when := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	view := sampleCollaborationView()
	view.Confirmation = &review.CollaborationConfirmationView{
		ConfirmedValues: view.AIPrediction.Decisions,
		ConfirmedBy:     map[string]string{"userId": "u-1"},
		ConfirmedAt:     &when,
	}
	shaped := shapeAgentCollaborationReview("wi-1", view)
	if shaped.Kind != "collaboration" {
		t.Fatalf("kind = %q", shaped.Kind)
	}
	// Findings / Items 在契约里是数组。nil 会序列化成 null，消费方按数组读就炸。
	if shaped.Findings == nil || shaped.Items == nil {
		t.Fatal("findings / items 不能是 nil")
	}
	c := shaped.Collaboration
	if c == nil {
		t.Fatal("collaboration 段缺失")
	}
	if c.ConfirmHandle == "" || c.QualityStatus != review.QualityPassed || c.RequirementID != "req-1" {
		t.Fatalf("关键字段缺失：%+v", c)
	}
	if c.AIPrediction == nil || c.AIPrediction.Promotion.TagCode != review.CollaborationTagPromo {
		t.Fatalf("预测没翻过来：%+v", c.AIPrediction)
	}
	if c.Confirmed == nil || c.ConfirmedBy != "u-1" || c.ConfirmedAt != "2026-09-22T10:00:00Z" {
		t.Fatalf("已确认信息没翻过来：%+v", c)
	}
	if !c.CanConfirm || c.CanRetry {
		t.Fatalf("权限位没照抄：%+v", c)
	}
	if shaped.Round.RoundNo != 2 {
		t.Fatalf("轮次没带上：%+v", shaped.Round)
	}
	// 人工那边可能给 nil 视图（周期还没起来），不能在这里 panic。
	if got := shapeAgentCollaborationReview("wi-1", nil); got.Kind != "collaboration" || got.Findings == nil {
		t.Fatalf("空视图应当安全降级：%+v", got)
	}
}

// 协同确认的两个"读与写之间变了"必须与质量审查同口径地翻成 REVIEW_STALE，
// 模型才知道该重新 review.get 拿新句柄，而不是换参数重试。
func TestCollaborationStaleCodesMapToReviewStale(t *testing.T) {
	for _, code := range []string{"COLLABORATION_CYCLE_STALE", "COLLABORATION_VERSION_STALE", "QUALITY_SUBMIT_STALE"} {
		if got := agentReviewError(review.NewError(409, code, "x", true)); !errors.Is(got, ErrAgentReviewStale) {
			t.Fatalf("%s 没翻成 REVIEW_STALE：%v", code, got)
		}
	}
	// 反证：别的码不能被一并吞掉，否则"质量审查没过"会被说成"过期了，重读一次"，
	// 模型重读一次照样不过，死循环。
	other := review.NewError(409, "COLLABORATION_QUALITY_NOT_PASSED", "x", false)
	if got := agentReviewError(other); errors.Is(got, ErrAgentReviewStale) {
		t.Fatalf("不该被翻成 REVIEW_STALE：%v", got)
	}
}

// 动作名走错时，要点名说清这个工作项支持哪两个动作，而不是回一句笼统的参数错。
func TestCollaborationRejectsForeignActions(t *testing.T) {
	l := &AgentMCPLogic{}
	_, err := l.actOnAgentCollaboration("wi-1", &types.AgentReviewActRequest{Action: agentReviewActionApply})
	if err == nil {
		t.Fatal("质量审查的动作不该被协同确认接受")
	}
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("应归为参数错：%v", err)
	}
	if errors.Is(err, ErrAgentNotAReviewWorkItem) {
		t.Fatalf("不能再说它不是审查类工作项：%v", err)
	}
	for _, want := range []string{agentCollaborationActionConfirm, agentCollaborationActionRetry} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("没说清支持哪些动作（缺 %q）：%v", want, err)
		}
	}
	// 动作对、句柄缺，要先在句柄这一关拦住：没有句柄就没有 guard。
	_, err = l.actOnAgentCollaboration("wi-1", &types.AgentReviewActRequest{Action: agentCollaborationActionConfirm})
	if err == nil || !strings.Contains(err.Error(), "confirm_handle") {
		t.Fatalf("缺句柄应当被拦并点名 confirm_handle：%v", err)
	}
}
