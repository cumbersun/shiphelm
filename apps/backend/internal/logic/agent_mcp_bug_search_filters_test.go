package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
)

// T94（BUG-1991）：codrive.bug.search 新增 created_by/created_at_start/created_at_end/order_by，
// 这几个纯解析函数是新参数正确性的核心，单独覆盖。

func TestResolveAgentBugOrderByDefaultsToUpdatedAtDesc(t *testing.T) {
	sortBy, sortOrder, err := resolveAgentBugOrderBy("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sortBy != "updated_at" || sortOrder != "desc" {
		t.Fatalf("sortBy=%q sortOrder=%q, want updated_at/desc (must not regress existing default)", sortBy, sortOrder)
	}
}

func TestResolveAgentBugOrderByAcceptsCreatedAtDesc(t *testing.T) {
	sortBy, sortOrder, err := resolveAgentBugOrderBy("created_at_desc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sortBy != "created_at" || sortOrder != "desc" {
		t.Fatalf("sortBy=%q sortOrder=%q", sortBy, sortOrder)
	}
}

func TestResolveAgentBugOrderByRejectsUnsupportedValue(t *testing.T) {
	if _, _, err := resolveAgentBugOrderBy("bug_seq_desc"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected ErrAgentValidation for unsupported order_by, got %v", err)
	}
}

func TestResolveAgentBugCreatedByResolvesMeFromContext(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-42")
	l := &AgentMCPLogic{ctx: ctx}

	createdBy, err := l.resolveAgentBugCreatedBy("me")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if createdBy != "user-42" {
		t.Fatalf("createdBy=%q, want user-42", createdBy)
	}
}

func TestResolveAgentBugCreatedByPassesThroughLiteralUserID(t *testing.T) {
	l := &AgentMCPLogic{ctx: context.Background()}

	createdBy, err := l.resolveAgentBugCreatedBy("user-99")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if createdBy != "user-99" {
		t.Fatalf("createdBy=%q, want user-99", createdBy)
	}
}

func TestResolveAgentBugCreatedByEmptyStaysEmpty(t *testing.T) {
	l := &AgentMCPLogic{ctx: context.Background()}

	createdBy, err := l.resolveAgentBugCreatedBy("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if createdBy != "" {
		t.Fatalf("createdBy=%q, want empty (must not force a filter when omitted)", createdBy)
	}
}

func TestResolveAgentBugCreatedByMeWithoutAuthenticatedUserFails(t *testing.T) {
	l := &AgentMCPLogic{ctx: context.Background()}

	if _, err := l.resolveAgentBugCreatedBy("me"); err == nil {
		t.Fatal("expected error when ctx has no authenticated user")
	}
}

func TestParseAgentBugTimeBoundAcceptsRFC3339(t *testing.T) {
	unix, err := parseAgentBugTimeBound("2026-08-25T00:00:00Z", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2026, 8, 25, 0, 0, 0, 0, time.UTC).Unix()
	if unix != want {
		t.Fatalf("unix=%d, want %d", unix, want)
	}
}

func TestParseAgentBugTimeBoundDateOnlyStartIsMidnight(t *testing.T) {
	unix, err := parseAgentBugTimeBound("2026-08-25", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2026, 8, 25, 0, 0, 0, 0, time.UTC).Unix()
	if unix != want {
		t.Fatalf("unix=%d, want %d", unix, want)
	}
}

func TestParseAgentBugTimeBoundDateOnlyEndIsEndOfDay(t *testing.T) {
	unix, err := parseAgentBugTimeBound("2026-08-25", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2026, 8, 25, 23, 59, 59, 0, time.UTC).Unix()
	if unix != want {
		t.Fatalf("unix=%d, want %d", unix, want)
	}
}

func TestParseAgentBugTimeBoundEmptyIsZero(t *testing.T) {
	unix, err := parseAgentBugTimeBound("", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if unix != 0 {
		t.Fatalf("unix=%d, want 0 (no bound)", unix)
	}
}

func TestParseAgentBugTimeBoundRejectsGarbage(t *testing.T) {
	if _, err := parseAgentBugTimeBound("not-a-date", false); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected ErrAgentValidation, got %v", err)
	}
}

// SearchBugs 在触达任何 Model 依赖之前先做参数校验，倒挂的时间区间必须在这一层就拦下，
// 不需要搭建完整 svcCtx 即可验证（requirementID 留空跳过 lifecycle 检查）。
func TestSearchBugsRejectsInvertedCreatedAtRange(t *testing.T) {
	l := &AgentMCPLogic{ctx: context.Background()}
	req := &types.AgentBugSearchRequest{
		CreatedAtStart: "2026-08-25T00:00:00Z",
		CreatedAtEnd:   "2026-08-01T00:00:00Z",
	}

	if _, err := l.SearchBugs(req); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected ErrAgentValidation for inverted created_at range, got %v", err)
	}
}
