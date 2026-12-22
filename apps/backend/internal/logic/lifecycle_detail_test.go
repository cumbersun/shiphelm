package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestBuildRequirementDetailFromDBIncludesExactVersion(t *testing.T) {
	t.Parallel()

	updatedAt := time.Date(2026, time.July, 28, 5, 36, 46, 123456000, time.UTC)
	logicSvc := &LifecycleAPILogic{
		ctx:    context.Background(),
		svcCtx: &svc.ServiceContext{},
	}

	requirement, err := logicSvc.buildRequirementDetailFromDBWithOptions(
		&model.Requirements{
			Id:        "req-1",
			Title:     "测试回归",
			UpdatedAt: updatedAt,
		},
		lifecycleRequirementDetailOptions{includeMembers: false},
	)
	if err != nil {
		t.Fatalf("buildRequirementDetailFromDBWithOptions() error = %v", err)
	}

	want := updatedAt.Format(time.RFC3339Nano)
	if requirement.Version != want {
		t.Fatalf("version = %q, want %q", requirement.Version, want)
	}
}

func TestBuildRequirementDetailIncludesRequiresTranslation(t *testing.T) {
	t.Parallel()

	logicSvc := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{}}
	requirement, err := logicSvc.buildRequirementDetailFromDBWithOptions(
		&model.Requirements{
			Id:                  "req-translation",
			Title:               "翻译需求",
			RequiresTranslation: true,
			UpdatedAt:           time.Now(),
		},
		lifecycleRequirementDetailOptions{includeMembers: false},
	)
	if err != nil {
		t.Fatalf("buildRequirementDetailFromDBWithOptions() error = %v", err)
	}
	if !requirement.RequiresTranslation {
		t.Fatal("requiresTranslation = false, want true")
	}
}

func TestBuildRequirementDetailIncludesSecurityAcceptanceInfo(t *testing.T) {
	t.Parallel()

	logicSvc := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{}}
	requirement, err := logicSvc.buildRequirementDetailFromDBWithOptions(
		&model.Requirements{
			Id:        "req-security-acceptance",
			Title:     "安全验收信息回显",
			Extra:     `{"lifecycle":{"securityAcceptanceInfo":"已完成渗透测试，报告见附件"}}`,
			UpdatedAt: time.Now(),
		},
		lifecycleRequirementDetailOptions{includeMembers: false},
	)
	if err != nil {
		t.Fatalf("buildRequirementDetailFromDBWithOptions() error = %v", err)
	}
	if requirement.SecurityAcceptanceInfo != "已完成渗透测试，报告见附件" {
		t.Fatalf("securityAcceptanceInfo = %q", requirement.SecurityAcceptanceInfo)
	}
}

func TestBuildRequirementDetailFromDBIncludesExpectedReleaseDates(t *testing.T) {
	t.Parallel()

	logicSvc := &LifecycleAPILogic{
		ctx:    context.Background(),
		svcCtx: &svc.ServiceContext{},
	}
	fe := time.Date(2026, time.August, 22, 0, 0, 0, 0, time.UTC)
	server := time.Date(2026, time.August, 23, 0, 0, 0, 0, time.UTC)

	requirement, err := logicSvc.buildRequirementDetailFromDBWithOptions(
		&model.Requirements{
			Id:                        "req-1",
			Title:                     "按端期望发布日",
			FeExpectedReleaseDate:     sql.NullTime{Time: fe, Valid: true},
			ServerExpectedReleaseDate: sql.NullTime{Time: server, Valid: true},
			UpdatedAt:                 time.Now(),
		},
		lifecycleRequirementDetailOptions{includeMembers: false},
	)
	if err != nil {
		t.Fatalf("buildRequirementDetailFromDBWithOptions() error = %v", err)
	}
	if requirement.FeExpectedReleaseDate == nil || *requirement.FeExpectedReleaseDate != "2026-08-22" {
		t.Fatalf("feExpectedReleaseDate = %v, want 2026-08-22", requirement.FeExpectedReleaseDate)
	}
	if requirement.AppExpectedReleaseDate != nil {
		t.Fatalf("appExpectedReleaseDate = %v, want nil", requirement.AppExpectedReleaseDate)
	}
	if requirement.ServerExpectedReleaseDate == nil || *requirement.ServerExpectedReleaseDate != "2026-08-23" {
		t.Fatalf("serverExpectedReleaseDate = %v, want 2026-08-23", requirement.ServerExpectedReleaseDate)
	}
}

func TestBuildRequirementDetailKeepsPrimaryAndDropsLeadFromCollaborationBusinesses(t *testing.T) {
	t.Parallel()

	logicSvc := &LifecycleAPILogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{
			BusinessLinkRepo: &fakeWebhookBusinessLinkRepo{requirementIDs: map[string][]string{
				"req-1": {"business-launch", "business-lead", "business-collaboration"},
			}},
		},
	}

	requirement, err := logicSvc.buildRequirementDetailFromDBWithOptions(
		&model.Requirements{
			Id:             "req-1",
			Title:          "业务线展示回归",
			BusinessId:     sql.NullString{String: "business-launch", Valid: true},
			LeadBusinessId: sql.NullString{String: "business-lead", Valid: true},
			UpdatedAt:      time.Now(),
		},
		lifecycleRequirementDetailOptions{includeMembers: false},
	)
	if err != nil {
		t.Fatalf("buildRequirementDetailFromDBWithOptions() error = %v", err)
	}

	// 协作业务线保留发起业务线，仅剔除主导业务线。
	if len(requirement.BusinessIDs) != 2 ||
		requirement.BusinessIDs[0] != "business-launch" ||
		requirement.BusinessIDs[1] != "business-collaboration" {
		t.Fatalf("businessIds = %v, want [business-launch business-collaboration]", requirement.BusinessIDs)
	}
}

func TestRequirementNodeToLifecycleCard(t *testing.T) {
	t.Parallel()

	node := &model.RequirementNodes{
		Id:        "node-v3",
		NodeCode:  "V3",
		Title:     "代码实现与审查",
		Status:    "active",
		SortOrder: 2,
		SkillId:   sql.NullString{String: "skill-1", Valid: true},
		Extra:     `{"lifecycle":{"cardId":"V3","runCompleted":true}}`,
	}
	phase := &model.RequirementPhases{
		PhaseCode: "IMPLEMENT",
		PhaseName: "阶段四：需求实施",
	}

	got, err := requirementNodeToLifecycleCard(node, phase, []string{"user-2", "user-1", "user-2"}, nil)
	if err != nil {
		t.Fatalf("requirementNodeToLifecycleCard() error = %v", err)
	}
	if got.Status != types.LifecycleCardStatusActive {
		t.Fatalf("status = %q, want %q", got.Status, types.LifecycleCardStatusActive)
	}
	if got.StatusText != "进行中" {
		t.Fatalf("statusText = %q, want 进行中", got.StatusText)
	}
	if got.Title != "代码实现与审查" {
		t.Fatalf("title = %q, want 代码实现与审查", got.Title)
	}
	if got.CardID != "V3" || got.NodeCode != "V3" {
		t.Fatalf("card identity = cardID:%q nodeCode:%q, want V3", got.CardID, got.NodeCode)
	}
	if got.NodeID != "node-v3" || got.RequirementNodeID != "node-v3" {
		t.Fatalf("node identity = nodeId:%q requirementNodeId:%q, want node-v3", got.NodeID, got.RequirementNodeID)
	}
	if got.PhaseName != "阶段四：需求实施" {
		t.Fatalf("phaseName = %q, want 阶段四：需求实施", got.PhaseName)
	}
	if got.Series != "V" {
		t.Fatalf("series = %q, want V", got.Series)
	}
	if got.SelectedSkillID == nil || *got.SelectedSkillID != "skill-1" {
		t.Fatalf("selectedSkillId = %v, want skill-1", got.SelectedSkillID)
	}
	if !got.RunCompleted {
		t.Fatal("runCompleted = false, want true")
	}
}

func TestParticipantGroupFromRoleKey(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"PM":  "PM",
		"PD":  "PD",
		"UI":  "UI",
		"QC":  "QC",
		"BE":  "DEV",
		"FE":  "DEV",
		"WBE": "DEV",
		"AI":  "",
	}

	for input, want := range cases {
		if got := participantGroupFromRoleKey(input); got != want {
			t.Fatalf("participantGroupFromRoleKey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestLifecycleParticipantsEmpty(t *testing.T) {
	t.Parallel()

	if !lifecycleParticipantsEmpty(types.LifecycleRoleParticipants{}) {
		t.Fatal("expected empty participants to be empty")
	}
	if lifecycleParticipantsEmpty(types.LifecycleRoleParticipants{PM: []string{"韩梅梅"}}) {
		t.Fatal("expected participants with PM to be non-empty")
	}
}

func TestLoadRequirementParticipantsFromExtraWithoutDBRows(t *testing.T) {
	t.Parallel()

	logicSvc := &LifecycleAPILogic{
		svcCtx: &svc.ServiceContext{},
	}
	participants, err := logicSvc.loadRequirementParticipantsFromExtra("req-1", types.LifecycleRoleParticipants{
		PM:  []string{},
		PD:  []string{},
		UI:  []string{},
		DEV: []string{},
		QC:  []string{},
	})
	if err != nil {
		t.Fatalf("loadRequirementParticipantsFromExtra() error = %v", err)
	}
	if len(participants.PM)+len(participants.PD)+len(participants.UI)+len(participants.DEV)+len(participants.QC) != 0 {
		t.Fatal("expected empty fallback when requirement model is not configured")
	}
}

type statusV2Phases struct{ model.RequirementPhasesModel }

func (statusV2Phases) FindByRequirement(context.Context, string) ([]*model.RequirementPhases, error) {
	return []*model.RequirementPhases{{Id: "p", PhaseCode: "RESEARCH", PhaseName: "设计", PhaseOrder: 1}}, nil
}

type statusV2Nodes struct{ model.RequirementNodesModel }

func (statusV2Nodes) FindByPhase(context.Context, string) ([]*model.RequirementNodes, error) {
	return []*model.RequirementNodes{{Id: "n", NodeCode: "design", Title: "设计", Status: "pending", InputContext: "{}", OutputSummary: "{}", Extra: "{}"}}, nil
}
func TestStatusV2DetailDoesNotStartPendingNode(t *testing.T) {
	sc := &svc.ServiceContext{}
	sc.RequirementPhasesModel = statusV2Phases{}
	sc.RequirementNodesModel = statusV2Nodes{}
	l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: sc}
	cards, phases, _, err := l.loadRequirementPhaseBundleFromDB("req", "")
	if err != nil {
		t.Fatal(err)
	}
	if cards["design"].Status != types.LifecycleCardStatusPending || phases[0].Cards[0].Status != types.LifecycleCardStatusPending {
		t.Fatal("read path started pending node", cards, phases)
	}
}
