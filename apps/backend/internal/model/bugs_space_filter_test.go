package model

import (
	"strings"
	"testing"
)

// buildWhere 是可见性的唯一出口，判断失误的后果是 Bug 从列表消失（漏看）
// 或出现在别的空间（泄漏）。这里逐个场景锁住生成的 SQL 形状。
func TestBuildWhereSpaceFilterSemantics(t *testing.T) {
	m := &customBugsModel{}
	const spaceID = "space-1"

	t.Run("开关关闭时与改造前完全一致：只按业务线反推，不出现 space_id", func(t *testing.T) {
		where, args, needJoin := m.buildWhere(BugsFilter{
			SpaceBusinessIDs:   []string{"biz-1"},
			SpaceID:            spaceID, // 即使传了也必须被忽略
			SpaceFilterEnabled: false,
		})
		if strings.Contains(where, "b.space_id") {
			t.Fatalf("开关关闭时不得引用 space_id，实际: %s", where)
		}
		if !strings.Contains(where, "b.primary_business_id = ANY($1)") {
			t.Fatalf("应保留原业务线条件，实际: %s", where)
		}
		if !needJoin {
			t.Error("业务线条件需要 join bug_business")
		}
		// 传入的 SpaceID 不该混进参数里，否则占位符会错位
		for _, a := range args {
			if s, ok := a.(string); ok && s == spaceID {
				t.Error("开关关闭时 SpaceID 不应进入查询参数")
			}
		}
	})

	t.Run("开关关闭且空间无业务线：维持返回空的旧行为", func(t *testing.T) {
		where, _, _ := m.buildWhere(BugsFilter{
			SpaceBusinessIDs:   []string{},
			SpaceFilterEnabled: false,
		})
		if !strings.Contains(where, "1 = 0") {
			t.Fatalf("旧语义下空间无业务线应返回空，实际: %s", where)
		}
	})

	t.Run("开关打开：space_id 命中 OR (为空则回退业务线)", func(t *testing.T) {
		where, args, needJoin := m.buildWhere(BugsFilter{
			SpaceBusinessIDs:   []string{"biz-1"},
			SpaceID:            spaceID,
			SpaceFilterEnabled: true,
		})
		if !strings.Contains(where, "b.space_id = $2") {
			t.Fatalf("应按 space_id 直接判定，实际: %s", where)
		}
		// 关键：存量（space_id IS NULL）必须仍能通过业务线被查到，
		// 否则回填未完成期间老数据会集体从列表消失。
		if !strings.Contains(where, "b.space_id IS NULL AND (b.primary_business_id = ANY($1)") {
			t.Fatalf("存量必须回退业务线判定，实际: %s", where)
		}
		if !needJoin {
			t.Error("回退分支仍需 join bug_business")
		}
		if len(args) != 2 || args[1] != spaceID {
			t.Fatalf("参数顺序应为 [业务线集合, spaceID]，实际: %#v", args)
		}
	})

	t.Run("开关打开且空间无业务线：仍能查到直属该空间的 Bug", func(t *testing.T) {
		// 这是 F11 放开业务线必填后的主场景——业务线为空的 Bug 只能靠 space_id 找到。
		// 旧语义在这里会一刀切成 1=0，把这些 Bug 全部吃掉。
		where, args, needJoin := m.buildWhere(BugsFilter{
			SpaceBusinessIDs:   []string{},
			SpaceID:            spaceID,
			SpaceFilterEnabled: true,
		})
		if !strings.Contains(where, "b.space_id = $1") {
			t.Fatalf("应按 space_id 查到直属 Bug，实际: %s", where)
		}
		if strings.Contains(where, "b.primary_business_id") {
			t.Fatalf("无业务线可反推时不应生成业务线条件，实际: %s", where)
		}
		if needJoin {
			t.Error("无业务线条件时不必 join bug_business")
		}
		if len(args) != 1 || args[0] != spaceID {
			t.Fatalf("参数应只有 spaceID，实际: %#v", args)
		}
	})

	t.Run("开关打开但未传空间：不加任何空间条件", func(t *testing.T) {
		where, _, _ := m.buildWhere(BugsFilter{
			SpaceFilterEnabled: true,
		})
		if strings.Contains(where, "b.space_id") || strings.Contains(where, "1 = 0") {
			t.Fatalf("未指定空间时不应有空间约束，实际: %s", where)
		}
	})
}
