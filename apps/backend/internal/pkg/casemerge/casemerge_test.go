package casemerge

import (
	"reflect"
	"testing"
)

func c(title string, steps ...Step) CaseData {
	return CaseData{
		Title:        title,
		Precondition: "前置",
		TestObject:   "UI",
		TestType:     "正常流程",
		Level:        "P1",
		Steps:        steps,
		CustomFields: map[string]string{"用例来源": "PRD方向性"},
		Tags:         []string{"t1"},
	}
}

func s(sid, step, expected string) Step { return Step{SID: sid, Step: step, Expected: expected} }

func TestScalarNonOverlapAutoMerge(t *testing.T) {
	base := c("标题", s("a", "s1", "e1"))
	mine := base
	mine.Title = "新标题" // mine 改标题
	theirs := base
	theirs.Precondition = "新前置" // theirs 改前置
	r := Merge(base, mine, theirs)
	if !r.Clean {
		t.Fatalf("non-overlapping scalar edits must auto-merge, conflicts=%v", r.Conflicts)
	}
	if r.Merged.Title != "新标题" || r.Merged.Precondition != "新前置" {
		t.Fatalf("merged = %+v", r.Merged)
	}
}

func TestScalarBothEditedSameValue(t *testing.T) {
	base := c("标题", s("a", "s1", "e1"))
	mine := base
	mine.Title = "一样"
	theirs := base
	theirs.Title = "一样"
	r := Merge(base, mine, theirs)
	if !r.Clean || r.Merged.Title != "一样" {
		t.Fatalf("identical edits must not conflict: %+v", r)
	}
}

func TestScalarConflict(t *testing.T) {
	base := c("标题", s("a", "s1", "e1"))
	mine := base
	mine.Title = "我的"
	theirs := base
	theirs.Title = "他的"
	r := Merge(base, mine, theirs)
	if r.Clean || len(r.Conflicts) != 1 || r.Conflicts[0].Element != ElementField || r.Conflicts[0].Key != "title" {
		t.Fatalf("expected single title conflict, got %+v", r.Conflicts)
	}
}

func TestStepsDifferentSIDEditsMerge(t *testing.T) {
	base := c("T", s("a", "s1", "e1"), s("b", "s2", "e2"))
	mine := c("T", s("a", "s1-改", "e1"), s("b", "s2", "e2"))
	theirs := c("T", s("a", "s1", "e1"), s("b", "s2", "e2-改"))
	r := Merge(base, mine, theirs)
	if !r.Clean {
		t.Fatalf("different-sid edits must merge, conflicts=%v", r.Conflicts)
	}
	want := []Step{s("a", "s1-改", "e1"), s("b", "s2", "e2-改")}
	if !reflect.DeepEqual(r.Merged.Steps, want) {
		t.Fatalf("steps = %+v", r.Merged.Steps)
	}
}

func TestStepsSameSIDBothEditedConflict(t *testing.T) {
	base := c("T", s("a", "s1", "e1"))
	mine := c("T", s("a", "s1-我", "e1"))
	theirs := c("T", s("a", "s1-他", "e1"))
	r := Merge(base, mine, theirs)
	if r.Clean || len(r.Conflicts) != 1 || r.Conflicts[0].Element != ElementStep || r.Conflicts[0].Key != "a" {
		t.Fatalf("expected step-a conflict, got %+v", r.Conflicts)
	}
}

func TestStepsDeleteVsEditConflict(t *testing.T) {
	base := c("T", s("a", "s1", "e1"), s("b", "s2", "e2"))
	mine := c("T", s("b", "s2", "e2"))                         // mine 删了 a
	theirs := c("T", s("a", "s1", "e1-改"), s("b", "s2", "e2")) // theirs 改了 a
	r := Merge(base, mine, theirs)
	if r.Clean || len(r.Conflicts) != 1 || r.Conflicts[0].Key != "a" {
		t.Fatalf("delete-vs-edit must conflict on sid a, got %+v", r.Conflicts)
	}
}

func TestStepsBothDeleteOK(t *testing.T) {
	base := c("T", s("a", "s1", "e1"), s("b", "s2", "e2"))
	mine := c("T", s("b", "s2", "e2"))
	theirs := c("T", s("b", "s2", "e2"))
	r := Merge(base, mine, theirs)
	if !r.Clean || len(r.Merged.Steps) != 1 || r.Merged.Steps[0].SID != "b" {
		t.Fatalf("both-delete must merge: %+v", r)
	}
}

func TestStepsBothInsertSamePositionTheirsFirst(t *testing.T) {
	base := c("T", s("a", "s1", "e1"))
	mine := c("T", s("a", "s1", "e1"), s("m1", "我的新步骤", "em"))
	theirs := c("T", s("a", "s1", "e1"), s("t1", "工作副本新步骤", "et"))
	r := Merge(base, mine, theirs)
	if !r.Clean {
		t.Fatalf("both-insert must merge, conflicts=%v", r.Conflicts)
	}
	got := []string{r.Merged.Steps[0].SID, r.Merged.Steps[1].SID, r.Merged.Steps[2].SID}
	want := []string{"a", "t1", "m1"} // 同位置：工作副本（theirs）先、提案/草稿（mine）后
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("insert order = %v, want %v", got, want)
	}
}

func TestStepsReorderOneSideWins(t *testing.T) {
	base := c("T", s("a", "s1", "e1"), s("b", "s2", "e2"))
	mine := c("T", s("b", "s2", "e2"), s("a", "s1", "e1")) // mine 重排
	theirs := base
	r := Merge(base, mine, theirs)
	if !r.Clean || r.Merged.Steps[0].SID != "b" {
		t.Fatalf("one-side reorder must win: %+v", r)
	}
}

func TestStepsReorderBothDifferConflict(t *testing.T) {
	base := c("T", s("a", "s1", "e1"), s("b", "s2", "e2"), s("c", "s3", "e3"))
	mine := c("T", s("b", "s2", "e2"), s("a", "s1", "e1"), s("c", "s3", "e3"))
	theirs := c("T", s("c", "s3", "e3"), s("a", "s1", "e1"), s("b", "s2", "e2"))
	r := Merge(base, mine, theirs)
	if r.Clean {
		t.Fatal("divergent reorders must conflict")
	}
	found := false
	for _, cf := range r.Conflicts {
		if cf.Element == ElementStepOrder {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected steps-order conflict, got %+v", r.Conflicts)
	}
}

func TestCustomFieldsByKey(t *testing.T) {
	base := c("T", s("a", "s1", "e1"))
	mine := base
	mine.CustomFields = map[string]string{"用例来源": "PRD方向性", "关联功能点": "F1"} // 新增键
	theirs := base
	theirs.CustomFields = map[string]string{"用例来源": "用户口头确认"} // 改既有键
	r := Merge(base, mine, theirs)
	if !r.Clean {
		t.Fatalf("different-key edits must merge, conflicts=%v", r.Conflicts)
	}
	if r.Merged.CustomFields["用例来源"] != "用户口头确认" || r.Merged.CustomFields["关联功能点"] != "F1" {
		t.Fatalf("custom fields = %+v", r.Merged.CustomFields)
	}
}

func TestCustomFieldSameKeyConflict(t *testing.T) {
	base := c("T", s("a", "s1", "e1"))
	mine := base
	mine.CustomFields = map[string]string{"用例来源": "我"}
	theirs := base
	theirs.CustomFields = map[string]string{"用例来源": "他"}
	r := Merge(base, mine, theirs)
	if r.Clean || r.Conflicts[0].Element != ElementCustomField || r.Conflicts[0].Key != "用例来源" {
		t.Fatalf("same-key conflict expected, got %+v", r.Conflicts)
	}
}

func TestTagsSetUnion(t *testing.T) {
	base := c("T", s("a", "s1", "e1")) // tags: t1
	mine := base
	mine.Tags = []string{"t1", "t2"} // mine 加 t2
	theirs := base
	theirs.Tags = []string{} // theirs 删 t1
	r := Merge(base, mine, theirs)
	if !r.Clean {
		t.Fatalf("tag set ops must merge, conflicts=%v", r.Conflicts)
	}
	if !reflect.DeepEqual(r.Merged.Tags, []string{"t2"}) {
		t.Fatalf("tags = %v, want [t2]", r.Merged.Tags)
	}
}

func TestDetailOrigins(t *testing.T) {
	base := c("标题", s("a", "s1", "e1"))
	mine := base
	mine.Title = "新标题"
	theirs := base
	theirs.Precondition = "新前置"
	r := Merge(base, mine, theirs)
	var mineSeen, theirsSeen bool
	for _, d := range r.Detail {
		if d.Origin == OriginMine && d.Key == "title" {
			mineSeen = true
		}
		if d.Origin == OriginTheirs && d.Key == "precondition" {
			theirsSeen = true
		}
	}
	if !mineSeen || !theirsSeen {
		t.Fatalf("merge detail must record per-element origins, got %+v", r.Detail)
	}
}

func TestNoChangesClean(t *testing.T) {
	base := c("T", s("a", "s1", "e1"))
	r := Merge(base, base, base)
	if !r.Clean || len(r.Detail) != 0 || !reflect.DeepEqual(r.Merged, base) {
		t.Fatalf("no-op merge must be clean and detail-free: %+v", r)
	}
}
