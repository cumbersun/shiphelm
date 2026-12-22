package logic

import (
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func TestRequirementPhaseToLifecycle(t *testing.T) {
	t.Parallel()

	phase := &model.RequirementPhases{
		Id:              "phase-1",
		PhaseCode:       "IMPLEMENT",
		PhaseName:       "阶段四：需求实施",
		PhaseOrder:      4,
		Status:          "ACTIVE",
		ProgressPercent: 62.5,
		StartedAt:       sql.NullTime{Valid: false},
		CompletedAt:     sql.NullTime{Valid: false},
		Summary:         sql.NullString{String: "实施中", Valid: true},
	}
	cards := []types.LifecyclePhaseCard{{CardID: "V3"}, {CardID: "T3"}}

	// T34：阶段状态改为由调用方按卡片实际状态推导后传入，不再读 phase.Status 这个死字段。
	// 这里显式传 ACTIVE，断言的是"传进来什么就展示什么"这层映射。
	got := requirementPhaseToLifecycle(phase, cards, "ACTIVE")

	if got.ID != "phase-1" {
		t.Fatalf("id = %q, want phase-1", got.ID)
	}
	if got.Status != "active" {
		t.Fatalf("status = %q, want active", got.Status)
	}
	if got.StatusText != "进行中" {
		t.Fatalf("statusText = %q, want 进行中", got.StatusText)
	}
	if len(got.Cards) != 2 {
		t.Fatalf("cards len = %d, want 2", len(got.Cards))
	}
	if got.Summary != "实施中" {
		t.Fatalf("summary = %q, want 实施中", got.Summary)
	}
}

// T34：requirement_phases.status 是只在建需求时写一次的死字段（全仓无运行时 UPDATE），
// 却被拿来决定要不要点亮当前阶段的卡片，导致阶段二以后的卡永不自动激活。
// 阶段状态改为按卡片实际状态推导，这里锁住推导规则。
func TestDerivePhaseStatus(t *testing.T) {
	t.Parallel()

	card := func(status types.LifecycleCardStatus) types.LifecyclePhaseCard {
		return types.LifecyclePhaseCard{Status: status}
	}

	sawUnfinished := false
	// 阶段一：全部完成 → done，且不占用"第一个未完成"的名额
	if got := derivePhaseStatus([]types.LifecyclePhaseCard{
		card(types.LifecycleCardStatusDone), card(types.LifecycleCardStatusSkipped),
	}, &sawUnfinished); got != "DONE" {
		t.Fatalf("all finished phase = %q, want DONE", got)
	}
	if sawUnfinished {
		t.Fatal("a finished phase must not consume the active slot")
	}

	// 阶段二：有未完成卡片 → 它是第一个未完成的阶段，active
	if got := derivePhaseStatus([]types.LifecyclePhaseCard{
		card(types.LifecycleCardStatusDone), card(types.LifecycleCardStatusPending),
	}, &sawUnfinished); got != "ACTIVE" {
		t.Fatalf("first unfinished phase = %q, want ACTIVE", got)
	}
	if !sawUnfinished {
		t.Fatal("the active phase must consume the active slot")
	}

	// 阶段三：同样未完成，但前面已有 active → pending
	if got := derivePhaseStatus([]types.LifecyclePhaseCard{
		card(types.LifecycleCardStatusPending),
	}, &sawUnfinished); got != "PENDING" {
		t.Fatalf("later unfinished phase = %q, want PENDING", got)
	}
}

// 空阶段不能挡住后续阶段——否则整条流程会永远卡在这个没有卡片的阶段上。
func TestDerivePhaseStatusTreatsEmptyPhaseAsDone(t *testing.T) {
	t.Parallel()

	sawUnfinished := false
	if got := derivePhaseStatus(nil, &sawUnfinished); got != "DONE" {
		t.Fatalf("empty phase = %q, want DONE", got)
	}
	if sawUnfinished {
		t.Fatal("empty phase must not consume the active slot")
	}
}

// terminated 的卡片视同已了结，不应把整个阶段永远钉在 active 上。
func TestDerivePhaseStatusCountsTerminatedAsSettled(t *testing.T) {
	t.Parallel()

	sawUnfinished := false
	got := derivePhaseStatus([]types.LifecyclePhaseCard{
		{Status: types.LifecycleCardStatusTerminated},
	}, &sawUnfinished)
	if got != "DONE" {
		t.Fatalf("terminated-only phase = %q, want DONE", got)
	}
}
