package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func agentReferenceString(value string) *string { return &value }

func TestAgentReferenceListsUseVisibleScopeAndFixedProjections(t *testing.T) {
	spaces := &agentResolveSpaceRepo{rows: []repo.SpaceRecord{
		{ID: "space-1", Name: "研发空间", Status: "ACTIVE"},
		{ID: "space-hidden", Name: "隐藏空间", Status: "ACTIVE"},
	}}
	businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
		"space-1": {
			{ID: "business-1", SpaceID: "space-1", SpaceName: "研发空间", Name: "平台业务线", Status: "ACTIVE"},
			{ID: "business-other", SpaceID: "space-1", SpaceName: "研发空间", Name: "其他业务线", Status: "ACTIVE"},
		},
		"space-hidden": {{ID: "business-hidden", Name: "隐藏业务线", Status: "ACTIVE"}},
	}}
	templates := &agentResolveTemplateRepo{rows: []repo.RequirementTemplateSummary{
		{ID: "template-1", TemplateKey: "standard", Name: "标准研发", Version: 2, Status: "PUBLISHED", IsDefault: true, Selectable: true},
		{ID: "template-disabled", TemplateKey: "disabled", Name: "不可选模板", Version: 1, Status: "PUBLISHED"},
		{ID: "template-draft", TemplateKey: "draft", Name: "草稿模板", Version: 1, Status: "DRAFT"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids":    []string{"space-1"},
		"authorized_business_ids": []string{"business-1"},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo: spaces, BusinessRepo: businesses,
		ModelStores: svc.ModelStores{RequirementTemplateRepo: templates},
	})

	templateResult, err := logicSvc.ListTemplates(&types.AgentTemplateListRequest{
		Keyword: agentReferenceString("STANDARD"), SpaceID: agentReferenceString("space-1"),
	})
	if err != nil || templateResult.Total != 1 || templateResult.Templates[0].ID != "template-1" || !templateResult.Templates[0].IsDefault {
		t.Fatalf("templates=%+v err=%v", templateResult, err)
	}
	if templates.lastStatus != "PUBLISHED" {
		t.Fatalf("template status=%q", templates.lastStatus)
	}
	if templates.lastSelectable == nil || !*templates.lastSelectable {
		t.Fatalf("template selectable=%v", templates.lastSelectable)
	}
	if len(spaces.lastFilter.SpaceIDs) != 1 || spaces.lastFilter.SpaceIDs[0] != "space-1" {
		t.Fatalf("template space filter=%+v", spaces.lastFilter)
	}

	spaceResult, err := logicSvc.ListSpaces(&types.AgentSpaceListRequest{Status: agentReferenceString("active")})
	if err != nil || spaceResult.Total != 1 || spaceResult.Spaces[0].ID != "space-1" {
		t.Fatalf("spaces=%+v err=%v", spaceResult, err)
	}
	if spaces.lastFilter.Status != "ACTIVE" || len(spaces.lastFilter.SpaceIDs) != 1 || spaces.lastFilter.SpaceIDs[0] != "space-1" {
		t.Fatalf("space filter=%+v", spaces.lastFilter)
	}

	businessResult, err := logicSvc.ListBusinesses(&types.AgentBusinessListRequest{
		Keyword: agentReferenceString("平台"), Status: agentReferenceString("ACTIVE"),
	})
	if err != nil || businessResult.Total != 1 || businessResult.Businesses[0].ID != "business-1" || businessResult.Businesses[0].Space.ID != "space-1" {
		t.Fatalf("businesses=%+v err=%v", businessResult, err)
	}
	filter := businesses.lastFilters[len(businesses.lastFilters)-1]
	if filter.Status != "ACTIVE" || filter.Keyword != "平台" || filter.BusinessIDs != nil || len(filter.SpaceIDs) != 1 || filter.SpaceIDs[0] != "space-1" {
		t.Fatalf("business filter=%+v", filter)
	}
}

// P0（2026-08-30）：超出可见范围的 space_id **必须报错**，不能静默返空。
//
// 旧断言写的是"返回空列表且 err == nil"。真机实测证明那是有害的：
// 模型把 space_id 抄错一位（6c6c376f… → 6c6f376f…），business.list 返回 total:0，
// 模型据此认定「该空间没有配置任何业务线和项目」，进而推导出
// 「需要管理员执行占位项目初始化脚本」——排查方向落到一个根本不存在的空间上。
//
// 空结果和「你给的 ID 不对」是两件事，混在一起会让调用方在错误方向上越走越远。
func TestAgentReferenceListsRejectSpaceOutsideVisibleScope(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids":    []string{"space-1"},
		"authorized_business_ids": []string{"business-1"},
	})
	spaces := &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "space-1", Name: "研发空间", Status: "ACTIVE"}}}
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo: spaces,
		BusinessRepo: &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
			"space-1": {{ID: "business-1", Name: "平台业务线", Status: "ACTIVE"}},
		}},
	})

	_, err := logicSvc.ListSpaces(&types.AgentSpaceListRequest{SpaceID: agentReferenceString("space-hidden")})
	if err == nil {
		t.Fatal("ListSpaces 对超出范围的 space_id 必须报错，不能静默返空")
	}
	// 错误要可行动：点名坏 ID、提示可能抄错、列出有效 ID，模型才能自行纠正
	for _, want := range []string{"space-hidden", "抄错", "space-1"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("ListSpaces 错误缺少 %q，模型无法据此纠正：%v", want, err)
		}
	}

	_, err = logicSvc.ListBusinesses(&types.AgentBusinessListRequest{SpaceID: agentReferenceString("space-hidden")})
	if err == nil {
		t.Fatal("ListBusinesses 对超出范围的 space_id 必须报错，不能静默返空")
	}
	for _, want := range []string{"space-hidden", "抄错", "space-1"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("ListBusinesses 错误缺少 %q：%v", want, err)
		}
	}

	// 反向保护：授权范围内的 space_id 必须正常返回数据，不能被一并改成报错
	ok, err := logicSvc.ListBusinesses(&types.AgentBusinessListRequest{SpaceID: agentReferenceString("space-1")})
	if err != nil || len(ok.Businesses) == 0 {
		t.Fatalf("授权范围内的空间必须正常返回，got=%+v err=%v", ok, err)
	}
	logicSvc.svcCtx.RequirementTemplateRepo = &agentResolveTemplateRepo{rows: []repo.RequirementTemplateSummary{{
		ID: "template-1", Status: "PUBLISHED",
	}}}
	_, err = logicSvc.ListTemplates(&types.AgentTemplateListRequest{SpaceID: agentReferenceString("space-hidden")})
	if err == nil {
		t.Fatal("ListTemplates 对超出范围的 space_id 必须报错，不能静默返空")
	}
	for _, want := range []string{"space-hidden", "抄错", "space-1"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("ListTemplates 错误缺少 %q：%v", want, err)
		}
	}
}

func TestAgentReferenceListsRejectInvalidFilters(t *testing.T) {
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{
		SpaceRepo: &agentResolveSpaceRepo{}, BusinessRepo: &agentResolveBusinessRepo{},
		ModelStores: svc.ModelStores{RequirementTemplateRepo: &agentResolveTemplateRepo{}},
	})
	if _, err := logicSvc.ListTemplates(&types.AgentTemplateListRequest{Keyword: agentReferenceString("")}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("template err=%v", err)
	}
	if _, err := logicSvc.ListTemplates(&types.AgentTemplateListRequest{SpaceID: agentReferenceString(string(make([]byte, 129)))}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("template space err=%v", err)
	}
	if _, err := logicSvc.ListSpaces(&types.AgentSpaceListRequest{Status: agentReferenceString("DELETED")}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("space err=%v", err)
	}
	if _, err := logicSvc.ListBusinesses(&types.AgentBusinessListRequest{BusinessID: agentReferenceString(string(make([]byte, 129)))}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("business err=%v", err)
	}
}

// 建单目录按可访问空间列出业务线，与 /api/businesses-tree 一致；
// 单据读权限中的个人 business IDs 不能屏蔽同空间可选择的业务线。
func TestAgentBusinessListIncludesCreationChoicesInVisibleSpace(t *testing.T) {
	for _, ids := range [][]string{{"legacy-sec"}, {}} {
		ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_space_ids": []string{"sec"}, "authorized_business_ids": ids,
		})
		businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
			"sec": {{ID: "legacy-sec", Name: "SEC", Status: "INACTIVE"}, {ID: "appsec", Name: "APPSEC", Status: "ACTIVE"}},
			"cex": {{ID: "sec-appsec", Name: "SEC-APPSEC", Status: "ACTIVE"}},
		}}
		l := NewAgentMCPLogic(ctx, &svc.ServiceContext{
			SpaceRepo:    &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "sec", Name: "SEC"}, {ID: "cex", Name: "CEX"}}},
			BusinessRepo: businesses,
		})
		result, err := l.ListBusinesses(&types.AgentBusinessListRequest{SpaceID: agentReferenceString("sec")})
		if err != nil || result.Total != 2 || result.Businesses[0].ID != "appsec" || result.Businesses[0].Space.ID != "sec" {
			t.Fatalf("business scope=%v result=%+v err=%v", ids, result, err)
		}
		if businesses.lastFilters[0].BusinessIDs != nil {
			t.Fatalf("creation directory must use space scope: %+v", businesses.lastFilters[0])
		}
	}
}

func TestAgentBusinessListEmptySpaceScopeCannotListOtherSpaces(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{}, "authorized_business_ids": []string{"legacy-sec"},
	})
	businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
		"sec": {{ID: "appsec", Name: "APPSEC", Status: "ACTIVE"}},
	}}
	l := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo: &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "sec", Name: "SEC"}}}, BusinessRepo: businesses,
	})
	for _, req := range []*types.AgentBusinessListRequest{nil, {SpaceID: agentReferenceString("sec")}} {
		result, err := l.ListBusinesses(req)
		if err != nil || result.Total != 0 || len(result.Businesses) != 0 || len(businesses.lastFilters) != 0 {
			t.Fatalf("empty space scope result=%+v filters=%+v err=%v", result, businesses.lastFilters, err)
		}
	}
}

func TestAgentBusinessListPreservesResultLimitAndPipedSpace(t *testing.T) {
	rows := make([]repo.BusinessRecord, agentBusinessListMaxItems+1)
	for i := range rows {
		rows[i] = repo.BusinessRecord{ID: fmt.Sprintf("business-%02d", i), Name: fmt.Sprintf("line-%02d", i)}
	}
	ctx := context.WithValue(context.Background(), ctxkey.CallerSpaceIDKey, "sec")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"sec", "cex"}, "authorized_business_ids": []string{},
	})
	logicSvc := NewAgentMCPLogic(ctx, &svc.ServiceContext{
		SpaceRepo: &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "sec"}, {ID: "cex"}}},
		BusinessRepo: &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
			"sec": rows, "cex": {{ID: "other-space", Name: "other-space"}},
		}},
	})
	result, err := logicSvc.ListBusinesses(nil)
	if err != nil || result.Total != len(rows) || len(result.Businesses) != agentBusinessListMaxItems {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	for i, business := range result.Businesses {
		if business.Space.ID != "sec" || business.ID != rows[i].ID {
			t.Fatalf("unexpected order or space: %+v", business)
		}
	}
}

type agentBusinessListFailureRepo struct{ repo.BusinessRepository }

func (agentBusinessListFailureRepo) List(context.Context, repo.BusinessListFilter) ([]repo.BusinessRecord, int64, error) {
	return nil, 0, repo.ErrBusinessRepositoryNotConfigured
}

func TestAgentBusinessListPropagatesRepositoryFailure(t *testing.T) {
	logicSvc := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{
		SpaceRepo: &agentResolveSpaceRepo{rows: []repo.SpaceRecord{{ID: "sec"}}}, BusinessRepo: agentBusinessListFailureRepo{},
	})
	if _, err := logicSvc.ListBusinesses(nil); !errors.Is(err, repo.ErrBusinessRepositoryNotConfigured) {
		t.Fatalf("repository failure was hidden: %v", err)
	}
}
