package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// REQ-4550：复盘字段是可选 JSONB 列，解析任何脏数据都不能让详情接口挂掉。
func TestParseBugRetrospective_NeverFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  sql.NullString
		want *types.BugRetrospective
	}{
		{"NULL 列", sql.NullString{}, nil},
		{"空串", sql.NullString{String: "", Valid: true}, nil},
		{"空对象", sql.NullString{String: "{}", Valid: true}, nil},
		{"非法 JSON", sql.NullString{String: "{oops", Valid: true}, nil},
		{"JSON 但不是对象", sql.NullString{String: "[1,2]", Valid: true}, nil},
		{"字段类型不对也不炸", sql.NullString{String: `{"missedTest":"yes","impactScope":123}`, Valid: true}, nil},
		{
			"正常数据",
			sql.NullString{String: `{"missedTest":false,"notMissedTestReason":"legacy_6m","impactScope":"<p>x</p>","codeReviewerIds":["u1"]}`, Valid: true},
			&types.BugRetrospective{
				MissedTest:          boolPtr(false),
				NotMissedTestReason: "legacy_6m",
				ImpactScope:         "<p>x</p>",
				CodeReviewerIds:     []string{"u1"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseBugRetrospective(tc.raw)
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(tc.want)
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("got %s, want %s", gotJSON, wantJSON)
			}
		})
	}
}

func TestMergeBugRetrospective_PatchSemantics(t *testing.T) {
	current := &types.BugRetrospective{
		MissedTest:          boolPtr(false),
		NotMissedTestReason: "legacy_6m",
		ImpactScope:         "<p>old</p>",
		Improvement:         "<p>keep</p>",
	}

	t.Run("只改传入字段，其余保留", func(t *testing.T) {
		got, err := mergeBugRetrospective(current, rawPatch(`{"impactScope":"<p>new</p>"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.ImpactScope != "<p>new</p>" || got.Improvement != "<p>keep</p>" || got.NotMissedTestReason != "legacy_6m" {
			t.Fatalf("merge broke untouched fields: %+v", got)
		}
	})

	t.Run("null 清空字段", func(t *testing.T) {
		got, err := mergeBugRetrospective(current, rawPatch(`{"improvement":null,"missedTest":null}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.Improvement != "" || got.MissedTest != nil {
			t.Fatalf("null should clear: %+v", got)
		}
	})

	t.Run("漏测改为是时自动清空原因", func(t *testing.T) {
		got, err := mergeBugRetrospective(current, rawPatch(`{"missedTest":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.NotMissedTestReason != "" {
			t.Fatalf("reason should be cleared, got %q", got.NotMissedTestReason)
		}
	})

	t.Run("枚举外的原因被拒绝", func(t *testing.T) {
		if _, err := mergeBugRetrospective(current, rawPatch(`{"notMissedTestReason":"whatever"}`)); err == nil {
			t.Fatal("expected enum validation error")
		}
	})

	t.Run("类型错误被拒绝而不是静默丢弃", func(t *testing.T) {
		if _, err := mergeBugRetrospective(current, rawPatch(`{"missedReport":"yes"}`)); err == nil {
			t.Fatal("expected type error")
		}
	})

	t.Run("未知字段被拒绝", func(t *testing.T) {
		if _, err := mergeBugRetrospective(current, rawPatch(`{"foo":1}`)); err == nil {
			t.Fatal("expected unknown field error")
		}
	})

	t.Run("CR 人去重去空", func(t *testing.T) {
		got, err := mergeBugRetrospective(nil, rawPatch(`{"codeReviewerIds":[" u1 ","u1","","u2"]}`))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got.CodeReviewerIds, ",") != "u1,u2" {
			t.Fatalf("got %v", got.CodeReviewerIds)
		}
	})
}

func TestSerializeBugRetrospective_EmptyBecomesNull(t *testing.T) {
	if got := serializeBugRetrospective(&types.BugRetrospective{}); got.Valid {
		t.Fatalf("empty retrospective should serialize to NULL, got %q", got.String)
	}
	if got := serializeBugRetrospective(nil); got.Valid {
		t.Fatal("nil should serialize to NULL")
	}
	got := serializeBugRetrospective(&types.BugRetrospective{ImpactScope: "<p>x</p>"})
	if !got.Valid || !strings.Contains(got.String, `"impactScope":"<p>x</p>"`) {
		t.Fatalf("unexpected %+v", got)
	}
}

// 生产阶段 已解决 → 已关闭 必须先填缺陷根因与影响范围。
func TestEnsureRetrospectiveBeforeClose(t *testing.T) {
	l := &BugLogic{}
	for _, tc := range []struct {
		name    string
		phase   string
		from    string
		target  string
		note    string
		retro   string
		blocked bool
	}{
		{"生产+已解决→已关闭 缺根因", "prod", types.BugStatusResolved, types.BugStatusClosed, "", `{"impactScope":"<p>x</p>"}`, true},
		{"生产+已解决→已关闭 缺影响范围", "prod", types.BugStatusResolved, types.BugStatusClosed, "根因", ``, true},
		{"生产+已解决→已关闭 影响范围只有空标签", "prod", types.BugStatusResolved, types.BugStatusClosed, "根因", `{"impactScope":"<p><br></p>"}`, true},
		{"生产+已解决→已关闭 齐全放行", "prod", types.BugStatusResolved, types.BugStatusClosed, "根因", `{"impactScope":"<p>x</p>"}`, false},
		{"非生产不校验", "test", types.BugStatusResolved, types.BugStatusClosed, "", ``, false},
		{"生产 处理中→已关闭 不校验", "prod", types.BugStatusHandling, types.BugStatusClosed, "", ``, false},
		{"生产 已解决→其他状态 不校验", "prod", types.BugStatusResolved, types.BugStatusReopened, "", ``, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bug := &model.Bugs{
				DiscoveryPhase: tc.phase,
				Status:         tc.from,
				Note:           sql.NullString{String: tc.note, Valid: tc.note != ""},
				Retrospective:  sql.NullString{String: tc.retro, Valid: tc.retro != ""},
			}
			err := l.ensureRetrospectiveBeforeClose(bug, tc.target)
			if tc.blocked {
				if err == nil {
					t.Fatal("应当被拦住")
				}
				if !errors.Is(err, ErrAgentBusinessRule) {
					t.Errorf("应为业务规则错误，实际 %v", err)
				}
			} else if err != nil {
				t.Fatalf("不应被拦，实际 %v", err)
			}
		})
	}
}

func rawPatch(s string) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		panic(err)
	}
	return m
}

func TestBugPatchActivity_RetrospectiveUpdatedEvent(t *testing.T) {
	before := &model.Bugs{Id: "bug-1", Retrospective: sql.NullString{}}
	after := &model.Bugs{Id: "bug-1", Retrospective: sql.NullString{String: `{"impactScope":"<p>x</p>"}`, Valid: true}}
	commands := buildBugPatchActivityEvents(context.Background(), nil, before, after)
	found := false
	for _, command := range commands {
		if command.EventType == "bug_retrospective_updated" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected bug_retrospective_updated event, got %+v", commands)
	}
	if sentence := buildActivitySentence("bug", "bug_retrospective_updated", nil); sentence == nil || sentence.Verb != "更新了复盘信息" {
		t.Fatalf("unexpected sentence %+v", sentence)
	}
	// 未变化时不产生事件
	for _, command := range buildBugPatchActivityEvents(context.Background(), nil, after, after) {
		if command.EventType == "bug_retrospective_updated" {
			t.Fatal("unchanged retrospective must not emit an event")
		}
	}
}
