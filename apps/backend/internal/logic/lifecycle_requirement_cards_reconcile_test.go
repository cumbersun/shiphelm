package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// T45：改成员路径的 stale-extra 覆盖坑——以节点表为真相源校准 Cards 状态。
// 纯函数 mergeLifecycleNodeStatusesIntoCards 的行为护栏。

// 过期状态被节点表纠正（REQ-1866 场景：节点 skipped 了，card 还停在 active）。
func TestMergeLifecycleNodeStatusesIntoCardsFixesStaleStatus(t *testing.T) {
	t.Parallel()

	cards := map[string]types.LifecycleCardState{
		"DESIGN": {NodeCode: "DESIGN", Status: types.LifecycleCardStatusActive, Title: "设计"},
		"ACCEPT": {NodeCode: "ACCEPT", Status: types.LifecycleCardStatusPending},
	}
	mergeLifecycleNodeStatusesIntoCards(cards, map[string]string{
		"DESIGN": "skipped",
		"ACCEPT": "active",
	})

	if cards["DESIGN"].Status != types.LifecycleCardStatusSkipped {
		t.Fatalf("DESIGN status=%q, want skipped", cards["DESIGN"].Status)
	}
	if cards["DESIGN"].StatusText != "已跳过" {
		t.Fatalf("DESIGN statusText=%q, want 已跳过", cards["DESIGN"].StatusText)
	}
	// 其余 card 字段必须保留，不许被校准冲掉。
	if cards["DESIGN"].Title != "设计" {
		t.Fatalf("card metadata must be preserved, got title=%q", cards["DESIGN"].Title)
	}
	if cards["ACCEPT"].Status != types.LifecycleCardStatusActive {
		t.Fatalf("ACCEPT status=%q, want active", cards["ACCEPT"].Status)
	}
}

// 状态一致时不改写（幂等：重复跑不产生差异）。
func TestMergeLifecycleNodeStatusesIntoCardsIdempotent(t *testing.T) {
	t.Parallel()

	cards := map[string]types.LifecycleCardState{
		"DEV": {NodeCode: "DEV", Status: types.LifecycleCardStatusDone, StatusText: "已完成"},
	}
	mergeLifecycleNodeStatusesIntoCards(cards, map[string]string{"DEV": "done"})
	mergeLifecycleNodeStatusesIntoCards(cards, map[string]string{"DEV": "done"})

	if cards["DEV"].Status != types.LifecycleCardStatusDone || cards["DEV"].StatusText != "已完成" {
		t.Fatalf("idempotent merge must not drift, got %+v", cards["DEV"])
	}
}

// 节点状态大小写/空白不敏感（与 updateCardStatusInExtra 同口径）；
// cards 里没有的节点、空状态一律忽略。
func TestMergeLifecycleNodeStatusesIntoCardsNormalizesAndSkipsUnknown(t *testing.T) {
	t.Parallel()

	cards := map[string]types.LifecycleCardState{
		"QA": {NodeCode: "QA", Status: types.LifecycleCardStatusPending},
	}
	mergeLifecycleNodeStatusesIntoCards(cards, map[string]string{
		"QA":      " Active ",
		"UNKNOWN": "skipped",
		"EMPTY":   "",
	})

	if cards["QA"].Status != types.LifecycleCardStatusActive {
		t.Fatalf("QA status=%q, want active", cards["QA"].Status)
	}
	if _, exists := cards["UNKNOWN"]; exists {
		t.Fatal("unknown node code must not create a card")
	}
	if len(cards) != 1 {
		t.Fatalf("cards must stay size 1, got %d", len(cards))
	}
}
