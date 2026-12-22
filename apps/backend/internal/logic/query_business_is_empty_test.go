package logic

import (
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func leadBusinessResolver() queryengine.BusinessHierarchyResolver {
	return queryengine.BusinessHierarchyResolver{
		BaseResolver: queryengine.DirectColumnResolver{Expression: "r.lead_business_id"},
		LeafAlias:    "r_lead_business_leaf",
		ParentAlias:  "r_lead_business_parent",
	}
}

// F20：业务线为空的需求必须能被「主导业务线 · 为空」筛出来，且这条筛选不得报错。
//
// 风险不在语义，在类型：is_empty 走的是 buildBusinessHierarchyCondition 的 default 分支，
// 那里用 operator.GetOperator(OpIsEmpty).Build(resolved.Expression, ...)，
// 而 IsEmptyOperator 固定按**文本**处理，拼出 `expr IS NULL OR expr = ”`。
// 一旦 resolved.Expression 变成 uuid 列（例如有人"顺手"把排序表达式改回基列），
// PostgreSQL 会直接抛 22007 invalid_datetime_format/invalid_text_representation，
// 表现就是用户一点这个筛选整个列表报错——正是本条验收要防的。
//
// 2026-08-30 test 环境实测：617 条总数 = 24（为空）+ 593（不为空），精确互补、无报错。
func TestBusinessIsEmptyFilterStaysTextSafe(t *testing.T) {
	for _, op := range []operator.OperatorType{operator.OpIsEmpty, operator.OpIsNotEmpty} {
		condition, args, _, err := buildBusinessHierarchyCondition(
			leadBusinessResolver(), op, nil,
			queryengine.ResolveContext{ResourceAlias: "r"},
		)
		if err != nil {
			t.Fatalf("%s 构造失败：%v。用户点「为空」筛选会直接看到接口报错。", op, err)
		}
		if len(args) != 0 {
			t.Errorf("%s 不应带参数，实际 %v", op, args)
		}
		// 关键：拿去和 '' 比较的必须是文本表达式，不能是 uuid 基列。
		if regexp.MustCompile(`r\.lead_business_id[^)]*=\s*''`).MatchString(condition) {
			t.Errorf("%s 把 uuid 基列直接和 '' 比较：\n  %s\n"+
				"PostgreSQL 会抛 22007，用户点这个筛选整个列表报错。\n"+
				"排序表达式必须保持 COALESCE(NULLIF(<leaf>.name,''),'') 这种文本形态。", op, condition)
		}
		if !strings.Contains(condition, ".name") {
			t.Errorf("%s 的条件没有落在业务线名称上：\n  %s\n"+
				"空业务线是靠 LEFT JOIN 后 name 为空来识别的，换成别的列语义就不对了。", op, condition)
		}
	}
}

// 光有实现不够：字段本身必须把这两个操作符暴露给前端，否则筛选面板里根本选不到「为空」。
func TestLeadBusinessFieldExposesEmptyOperators(t *testing.T) {
	src := readLogicSource(t, "../queryengine/sources/requirement/fields.go")
	start := strings.Index(src, `Key:      "lead_business"`)
	if start < 0 {
		t.Fatal("找不到 lead_business 字段定义")
	}
	end := strings.Index(src[start:], `Key:      "collaborator_business"`)
	if end < 0 {
		end = len(src) - start
	}
	segment := src[start : start+end]
	for _, meta := range []string{"OpIsEmptyMeta", "OpIsNotEmptyMeta"} {
		if !strings.Contains(segment, meta) {
			t.Errorf("lead_business 未暴露 %s。\n"+
				"实现存在但字段不暴露＝筛选面板里选不到「为空」，"+
				"业务线留空的需求就没有任何办法被筛出来（F20 验收项）。", meta)
		}
	}
}
