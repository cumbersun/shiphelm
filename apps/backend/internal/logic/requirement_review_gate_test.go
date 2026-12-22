package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 业务含义：组合边沿触发器判定。
// 单独的质量审查完成不应越过这条边沿；仅在 "设计中" 翻篇到非"设计中"、
// 且最终态不是"已完成"（完成态由需求收口路径独占）时返回 true。

func TestShouldEmitRequirementReviewGateTransition(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		before, after string
		want          bool
	}{
		{name: "before 设计中 → after 开发中（中间态）放行", before: "设计中", after: "开发中", want: true},
		{name: "before 设计中 → after 测试中（中间态）放行", before: "设计中", after: "测试中", want: true},
		{name: "before 设计中 → after 已完成（独占收口）跳过", before: "设计中", after: "已完成", want: false},
		{name: "before 设计中 → after 设计中（自身）跳过", before: "设计中", after: "设计中", want: false},
		{name: "before 开发中 → after 测试中（不是 设计中 翻篇）跳过", before: "开发中", after: "测试中", want: false},
		{name: "before 设计中 → after 空 跳过", before: "设计中", after: "", want: false},
		{name: "before 空 → after 开发中 跳过", before: "", after: "开发中", want: false},
		{name: "before 含前后空格 仍然识别", before: "  设计中 ", after: "开发中", want: true},
		{name: "before 大小写不敏感：'DESIGN中' 不识别为 设计中", before: "DESIGN中", after: "开发中", want: false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := shouldEmitRequirementReviewGateTransition(tc.before, tc.after)
			if got != tc.want {
				t.Fatalf("shouldEmit(%q,%q)=%v, want %v", tc.before, tc.after, got, tc.want)
			}
		})
	}
}

// 回归：需求状态边沿事件必须按"转换"去重，而不是按"需求"永久去重。
// 之前 OperationID/DedupeKey 只由 requirementID 决定，Mongo activity_events 的
// dedupe_key 唯一索引会把"回滚后再完成"的第二条合法边沿事件静默吞掉：
// 第一次 设计中→待评审 有动态，回滚后再次完成却没有动态。
func TestRequirementReviewGateOperationIDIsScopedByTransition(t *testing.T) {
	t.Parallel()

	firstRound := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	secondRound := firstRound.Add(10 * time.Minute)

	first := requirementReviewGateOperationID("req-1", requirementReviewGateTransitionKey("node-research", firstRound))
	again := requirementReviewGateOperationID("req-1", requirementReviewGateTransitionKey("node-research", firstRound))
	if first != again {
		t.Fatalf("同一轮重复触发必须落在同一个 OperationID 上: %q vs %q", first, again)
	}
	if !strings.HasPrefix(first, "requirement_review_gate:req-1") {
		t.Fatalf("opID=%q", first)
	}

	// 回滚后重新完成 -> 新的转换身份 -> 必须能再发一条。
	second := requirementReviewGateOperationID("req-1", requirementReviewGateTransitionKey("node-research", secondRound))
	if second == first {
		t.Fatal("回滚后再次完成的边沿事件被按需求去重吞掉了")
	}
	// 超过 outbox.operation_id 上限时 normalizeActivityOperationID 会把 ID 丢掉，
	// 去重和事件都会失真，所以长度必须收敛。
	if len(second) > activityOperationIDMaxLen {
		t.Fatalf("opID too long: %d > %d (%q)", len(second), activityOperationIDMaxLen, second)
	}
}

// 转换身份 = "本轮评审锚点节点的完成版本"：
// 同一节点同一轮 -> 同 key（并发重发 / info+quality 同锚点共享一次边沿）；
// 节点被回滚重开再完成 -> 时间戳变化 -> 新 key。
func TestRequirementReviewGateTransitionKeyScopesByAnchorRound(t *testing.T) {
	t.Parallel()

	round := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	same := requirementReviewGateTransitionKey("node-research", round)
	if same == "" {
		t.Fatal("锚点节点 + 完成时间必须给出非空转换身份")
	}
	if again := requirementReviewGateTransitionKey("node-research", round); again != same {
		t.Fatalf("同一轮必须稳定: %q vs %q", again, same)
	}
	if redo := requirementReviewGateTransitionKey("node-research", round.Add(time.Hour)); redo == same {
		t.Fatal("回滚重开再完成必须得到新的转换身份")
	}
	if other := requirementReviewGateTransitionKey("node-start", round); other == same {
		t.Fatal("不同锚点节点不能共用转换身份")
	}
	if empty := requirementReviewGateTransitionKey("", round); empty != "" {
		t.Fatalf("拿不到锚点节点时应返回空 key 交给兜底: %q", empty)
	}
	if empty := requirementReviewGateTransitionKey("node-research", time.Time{}); empty != "" {
		t.Fatalf("拿不到完成时间时应返回空 key 交给兜底: %q", empty)
	}
}

func newReviewGateTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("open gorm: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return gormDB, mock
}

// 回归：转换身份必须读"评审工项锚点节点本轮的完成版本"。
// 真实缺陷：需求回滚后重新完成，第二、第三条边沿事件在 outbox 里用的是完全相同的
// OperationID/DedupeKey（Mongo dedupe_key 唯一索引只留第一条），时间线上就"没有动态"。
func TestLoadRequirementReviewGateTransitionKeyUsesAnchorNodeRound(t *testing.T) {
	t.Parallel()

	roundOne := time.Date(2026, 9, 21, 11, 16, 15, 0, time.UTC)
	roundTwo := roundOne.Add(30 * time.Minute)
	db, mock := newReviewGateTestDB(t)
	const reviewWorkItemID = "review-wi-1"
	query := `COALESCE\(n\.completed_at, n\.updated_at\)`

	mock.ExpectQuery(query).
		WithArgs(reviewWorkItemID).
		WillReturnRows(sqlmock.NewRows([]string{"node_id", "anchor_at"}).AddRow("node-research", roundOne))
	first := loadRequirementReviewGateTransitionKey(context.Background(), db, reviewWorkItemID, roundOne.Add(3*time.Second))
	if first != requirementReviewGateTransitionKey("node-research", roundOne) {
		t.Fatalf("转换身份必须来自锚点节点完成版本: %q", first)
	}

	// 回滚把节点打回重开，再完成时锚点节点的时间戳变了 -> 新的转换身份 -> 新的 OperationID。
	mock.ExpectQuery(query).
		WithArgs(reviewWorkItemID).
		WillReturnRows(sqlmock.NewRows([]string{"node_id", "anchor_at"}).AddRow("node-research", roundTwo))
	second := loadRequirementReviewGateTransitionKey(context.Background(), db, reviewWorkItemID, roundTwo)
	if second == first {
		t.Fatal("回滚后再次完成仍拿到同一个转换身份")
	}
	if requirementReviewGateOperationID("req-1", second) == requirementReviewGateOperationID("req-1", first) {
		t.Fatal("回滚后再次完成的边沿事件仍会撞 dedupe key 被吞掉")
	}

	// 拿不到锚点节点时退回"评审工项 + 本次完成时刻"，保证事件身份非空且当次稳定。
	mock.ExpectQuery(query).
		WithArgs("review-wi-2").
		WillReturnRows(sqlmock.NewRows([]string{"node_id", "anchor_at"}))
	fallback := loadRequirementReviewGateTransitionKey(context.Background(), db, "review-wi-2", roundTwo)
	if fallback == "" {
		t.Fatal("拿不到锚点节点时必须退回可用的转换身份")
	}
	if again := loadRequirementReviewGateTransitionKey(context.Background(), db, "review-wi-2", roundTwo); again == "" {
		t.Fatal("兜底转换身份必须稳定非空")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}