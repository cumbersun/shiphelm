package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

const (
	agentRefRequirementUUID = "c5ffdd28-5848-49df-b953-6f38a314599b"
	agentRefRequirementNo   = "REQ-2847"
)

func newAgentRequirementRefLogic(t *testing.T, seed ...*model.Requirements) (*AgentMCPLogic, *fakeRequirementsModel) {
	t.Helper()
	requirements := newFakeRequirementsModel()
	for _, row := range seed {
		requirements.seed(row)
	}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: requirements}}
	return NewAgentMCPLogic(ctx, svcCtx), requirements
}

// UUID 入参必须零行为变化：原样返回，且不额外发起一次编号查询。
func TestResolveAgentRequirementRefKeepsUUIDUntouched(t *testing.T) {
	l, requirements := newAgentRequirementRefLogic(t)

	resolved, err := l.resolveAgentRequirementRef(agentRefRequirementUUID)
	if err != nil {
		t.Fatalf("uuid must not error: %v", err)
	}
	if resolved != agentRefRequirementUUID {
		t.Fatalf("resolved=%q want %q", resolved, agentRefRequirementUUID)
	}
	if requirements.findByNoCalls != 0 {
		t.Fatalf("uuid input must not hit the requirement-no lookup, calls=%d", requirements.findByNoCalls)
	}
}

func TestResolveAgentRequirementRefAcceptsRequirementNo(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t, &model.Requirements{
		Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo, Title: "abee需要支持评论",
	})

	resolved, err := l.resolveAgentRequirementRef(agentRefRequirementNo)
	if err != nil {
		t.Fatalf("REQ-XXXX must resolve: %v", err)
	}
	if resolved != agentRefRequirementUUID {
		t.Fatalf("resolved=%q want %q", resolved, agentRefRequirementUUID)
	}
}

// 模型输出大小写不稳定，小写编号必须同样命中。
func TestResolveAgentRequirementRefIsCaseInsensitive(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t, &model.Requirements{
		Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo,
	})

	resolved, err := l.resolveAgentRequirementRef("req-2847")
	if err != nil {
		t.Fatalf("lowercase must resolve: %v", err)
	}
	if resolved != agentRefRequirementUUID {
		t.Fatalf("resolved=%q want %q", resolved, agentRefRequirementUUID)
	}
}

// 查不到的编号必须明确报错，不能透传：下游 requirements.id 是 uuid 列，
// 拿 "REQ-9999" 去查会触发 SQLSTATE 22P02 变成 500，而不是一句干净的没找到。
// 2026-09-02 真机实测复现过这条。
func TestResolveAgentRequirementRefRejectsUnknownNo(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t)

	_, err := l.resolveAgentRequirementRef("REQ-9999")
	if !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("unknown requirement no must fail cleanly, err=%v", err)
	}
}

func TestResolveAgentRequirementRefPassesBlankThrough(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t)

	resolved, err := l.resolveAgentRequirementRef("   ")
	if err != nil || resolved != "   " {
		t.Fatalf("blank ref must pass through untouched, got %q err=%v", resolved, err)
	}
}

// 回归钉子：既有调用方与历史数据里存在 "req-1" 这类非 UUID 短 ID，
// 它们必须原样透传——把"凡非 UUID 皆按编号解析"当规则会直接打穿这批用例。
func TestResolveAgentRequirementRefRejectsUnknownShortID(t *testing.T) {
	l, requirements := newAgentRequirementRefLogic(t)

	// req-1 落在 REQ-<数字> 形状内且查不到，按新语义报错而不是透传。
	if _, err := l.resolveAgentRequirementRef("req-1"); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("unknown short id in number shape must fail cleanly, err=%v", err)
	}
	// req-1 落在 REQ-<数字> 形状内，会查一次原样、再查一次大写（大小写降级），共 2 次。
	if requirements.findByNoCalls != 2 {
		t.Fatalf("expected the original + uppercase lookups, calls=%d", requirements.findByNoCalls)
	}
}

// 非 REQ-<数字> 形状的输入连库都不该碰。
func TestResolveAgentRequirementRefRejectsUnresolvableInput(t *testing.T) {
	l, requirements := newAgentRequirementRefLogic(t)

	// 既不是 UUID 也不是编号：当场拒绝，别送进下游的 uuid 列（会炸成 500 并回显原始输入）。
	_, err := l.resolveAgentRequirementRef("some-title")
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("unresolvable input must be rejected, err=%v", err)
	}
	if requirements.findByNoCalls != 0 {
		t.Fatalf("unresolvable input must not hit the database, calls=%d", requirements.findByNoCalls)
	}
}

// 软删的需求不能被编号召回，否则等于绕开删除。
func TestResolveAgentRequirementRefSkipsSoftDeleted(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t, &model.Requirements{
		Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo,
		DeletedAt: sql.NullTime{Time: time.Now(), Valid: true},
	})

	if _, err := l.resolveAgentRequirementRef(agentRefRequirementNo); !errors.Is(err, ErrRequirementNotFound) {
		t.Fatalf("soft-deleted requirement must not resolve by no, err=%v", err)
	}
}

// 需求出口：GetRequirementContext 直接吃 REQ-XXXX，省掉 entity.resolve 一跳。
func TestGetRequirementContextAcceptsRequirementNo(t *testing.T) {
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{
		Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo,
		Title: "abee需要支持评论", Extra: `{}`,
	})
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            requirements,
		RequirementParticipantsModel: &requirementContextParticipantsModel{},
		RequirementNodesModel:        &requirementContextNodesModel{rows: []*model.RequirementNodes{}},
		UsersModel:                   &requirementContextUsersModel{},
		RolesModel:                   &requirementContextRolesModel{},
	}}

	result, err := NewAgentMCPLogic(ctx, svcCtx).GetRequirementContext(agentRefRequirementNo, []string{"nodes"})
	if err != nil {
		t.Fatalf("context by requirement no must succeed: %v", err)
	}
	if result.Requirement.ID != agentRefRequirementUUID {
		t.Fatalf("requirement id=%q want %q", result.Requirement.ID, agentRefRequirementUUID)
	}
}

// REQ-2847 现场反馈：用户随口问"那 2256 呢"，AI 回答查不到，但 REQ-2256 是存在的。
// 根因是两层判据不一致——SQL 层 requirement_no ILIKE '%2256%' 能捞出该行，
// 内存层却只做编号全等比较（"req-2256" != "2256"）把它又扔掉了；
// 而标题走的是子串匹配，于是纯数字就掉进这道裂缝。
func TestAgentRequirementMatchTierAcceptsBareNumber(t *testing.T) {
	row := &model.Requirements{Id: "uuid-2256", RequirementNo: "REQ-2256", Title: "分润加成"}

	if tier := agentRequirementMatchTier("2256", row); tier != agentMatchExactNumber {
		t.Fatalf("bare number must match the requirement number, tier=%v", tier)
	}
}

func TestAgentRequirementMatchTierKeepsFullNumberExact(t *testing.T) {
	row := &model.Requirements{Id: "uuid-2256", RequirementNo: "REQ-2256"}

	if tier := agentRequirementMatchTier("req-2256", row); tier != agentMatchExactNumber {
		t.Fatalf("full number must stay an exact-number match, tier=%v", tier)
	}
}

// 数字必须整段相等：2256 不能命中 REQ-22560，否则等于把精确解析退化成前缀猜测。
func TestAgentRequirementMatchTierRejectsPartialNumber(t *testing.T) {
	row := &model.Requirements{Id: "uuid-22560", RequirementNo: "REQ-22560", Title: "无关标题"}

	if tier := agentRequirementMatchTier("2256", row); tier != agentMatchNone {
		t.Fatalf("partial number must not match, tier=%v", tier)
	}
}

// 纯数字恰好出现在标题里时，仍按标题子串的既有档位处理，不被编号规则抬高。
func TestAgentRequirementMatchTierStillMatchesTitleSubstring(t *testing.T) {
	row := &model.Requirements{Id: "uuid-1", RequirementNo: "REQ-9", Title: "限价单 2256 精度"}

	if tier := agentRequirementMatchTier("2256", row); tier != agentMatchSubstring {
		t.Fatalf("title substring must keep its own tier, tier=%v", tier)
	}
}

// 用户口语里常常只报数字（"那 2256 呢"）；entity.resolve 早就认，读取入口也必须认，
// 否则同一个编号在不同工具里时灵时不灵。
func TestResolveAgentRequirementRefAcceptsBareNumber(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t, &model.Requirements{
		Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo,
	})

	resolved, err := l.resolveAgentRequirementRef("2847")
	if err != nil || resolved != agentRefRequirementUUID {
		t.Fatalf("bare number must resolve, got %q err=%v", resolved, err)
	}
}

// 任意字符串一律拒绝，不能让它走到 SQL 那一层。
func TestResolveAgentRequirementRefRejectsArbitraryStrings(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t)
	for _, bad := range []string{"abc", "权限测试", "'; drop table x --", "REQ-"} {
		if _, err := l.resolveAgentRequirementRef(bad); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("input %q must be rejected, err=%v", bad, err)
		}
	}
}

func TestGetRequirementContextReportsDeletedUUIDAsNotFound(t *testing.T) {
	l, _ := newAgentRequirementRefLogic(t, &model.Requirements{Id: agentRefRequirementUUID, RequirementNo: agentRefRequirementNo, DeletedAt: sql.NullTime{Time: time.Now(), Valid: true}})
	_, err := l.GetRequirementContext(agentRefRequirementUUID, nil)
	if got := ClassifyAgentMCPError(err); got.Status != 404 || got.Code != "OBJECT_NOT_FOUND" {
		t.Fatalf("classification %+v for %v", got, err)
	}
}
