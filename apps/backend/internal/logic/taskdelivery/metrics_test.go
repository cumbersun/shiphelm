package taskdelivery

import "testing"
import "time"

func TestSummaryKeepsOverdueOpenInTheOnTimeDenominator(t *testing.T) {
	now := time.Date(2026, 11, 11, 10, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	start := now.AddDate(0, 0, -10)
	duePast := now.AddDate(0, 0, -2)
	dueFuture := now.AddDate(0, 0, 3)
	doneOnTime := duePast.AddDate(0, 0, -1)
	tasks := []Task{
		{OwnerID: "a", OwnerName: "Ada", Start: &start, Due: &duePast, Done: &doneOnTime},
		{OwnerID: "a", OwnerName: "Ada", Start: &start, Due: &duePast},
		{OwnerID: "a", OwnerName: "Ada", Start: &start, Due: &dueFuture},
		{OwnerID: "a", OwnerName: "Ada"},
	}
	summary := summarize(tasks, now)
	if summary.Total != 4 || summary.Scheduled != 3 || summary.Unscheduled != 1 || summary.Due != 2 || summary.OnTime != 1 || summary.OverdueOpen != 1 {
		t.Fatalf("summary %+v", summary)
	}
	if summary.OnTimeRate == nil || *summary.OnTimeRate != 0.5 || summary.ScheduleRate == nil || *summary.ScheduleRate != 0.75 {
		t.Fatalf("rates %+v", summary)
	}
}

func TestZeroDueRateStaysEmptyAndWorstGroupSortsFirst(t *testing.T) {
	now := time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC)
	start := now.AddDate(0, 0, -5)
	due := now.AddDate(0, 0, -1)
	doneLate := now
	tasks := []Task{
		{OwnerID: "good", OwnerName: "Good", Business: "交易", Start: &start, Due: &due, Done: &due},
		{OwnerID: "bad", OwnerName: "Bad", Business: "交易", Start: &start, Due: &due, Done: &doneLate},
		{OwnerID: "none", OwnerName: "None", Business: "钱包"},
	}
	_, groups := Aggregate(tasks, "person", now)
	SortGroups(groups, "onTimeRate", "asc")
	if groups[0].Name != "Bad" || groups[len(groups)-1].Name != "None" || groups[len(groups)-1].OnTimeRate != nil {
		t.Fatalf("order %+v", names(groups))
	}
	_, biz := Aggregate(tasks, "biz", now)
	if len(biz) != 2 || biz[0].Name != "交易" || len(biz[0].Tasks) != 2 || biz[0].People != 2 {
		t.Fatalf("biz groups %+v", biz)
	}
}

func TestFilterMatchesOwnerNameAndBusinessTogether(t *testing.T) {
	tasks := []Task{
		{ID: "1", OwnerName: "Ada Lee", BusinessID: "pay"},
		{ID: "2", OwnerName: "Ada Lee", BusinessID: "wallet", BusinessParentID: "pay"},
		{ID: "3", OwnerName: "Ada Lee", BusinessID: "spot"},
		{ID: "4", OwnerName: "Ben", BusinessID: "pay"},
	}
	ids := func(items []Task) []string {
		out := []string{}
		for _, item := range items {
			out = append(out, item.ID)
		}
		return out
	}
	if got := ids(Filter(tasks, " ada ", nil)); len(got) != 3 {
		t.Fatalf("name only %v", got)
	}
	if got := ids(Filter(tasks, "", []string{"pay"})); len(got) != 3 || got[2] != "4" {
		t.Fatalf("business includes children %v", got)
	}
	if got := ids(Filter(tasks, "ada", []string{"pay"})); len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Fatalf("name and business %v", got)
	}
	if got := ids(Filter(tasks, "", []string{"wallet"})); len(got) != 1 || got[0] != "2" {
		t.Fatalf("child business %v", got)
	}
}

func TestFilterMatchesAnySelectedBusiness(t *testing.T) {
	tasks := []Task{
		{ID: "1", OwnerName: "Ada", BusinessID: "pay"},
		{ID: "2", OwnerName: "Ada", BusinessID: "wallet", BusinessParentID: "pay"},
		{ID: "3", OwnerName: "Ada", BusinessID: "spot"},
		{ID: "4", OwnerName: "Ben", BusinessID: "earn"},
	}
	got := Filter(tasks, "ada", []string{" wallet ", "spot", ""})
	if len(got) != 2 || got[0].ID != "2" || got[1].ID != "3" {
		t.Fatalf("any selected business with name %v", got)
	}
	if got := Filter(tasks, "", []string{"", " "}); len(got) != 4 {
		t.Fatalf("blank businesses should not filter %v", got)
	}
}

func TestCustomRangeIncludesBothDays(t *testing.T) {
	start, end, ok := CustomRange("2026-10-03", "2026-11-02")
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	if !ok || !start.Equal(time.Date(2026, 10, 3, 0, 0, 0, 0, loc)) || !end.Equal(time.Date(2026, 11, 3, 0, 0, 0, 0, loc)) {
		t.Fatalf("range %v %v %v", start, end, ok)
	}
	for _, pair := range [][2]string{{"2026-11-02", "2026-10-03"}, {"", "2026-10-03"}, {"2026/10/03", "2026-11-02"}} {
		if _, _, ok := CustomRange(pair[0], pair[1]); ok {
			t.Fatalf("expected invalid %v", pair)
		}
	}
}

func TestRoleAndBusinessCountDistinctOwners(t *testing.T) {
	now := time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC)
	tasks := []Task{
		{OwnerID: "a", OwnerName: "Ada", Role: "产品", Business: "交易"},
		{OwnerID: "a", OwnerName: "Ada", Role: "产品", Business: "交易"},
		{OwnerID: "b", OwnerName: "Ben", Role: "产品", Business: "交易"},
		{OwnerID: "", OwnerName: "", Role: "测试", Business: "交易"},
		{OwnerID: "", OwnerName: "", Role: "测试", Business: "交易"},
	}
	_, roles := Aggregate(tasks, "role", now)
	people := map[string]int{}
	for _, group := range roles {
		people[group.Name] = group.People
	}
	if people["产品"] != 2 || people["测试"] != 1 {
		t.Fatalf("role people %+v", people)
	}
}

func TestDeadlineOnlyAcceptanceTaskCountsAsScheduled(t *testing.T) {
	now := time.Date(2026, 11, 11, 10, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	due := time.Date(2026, 11, 16, 23, 59, 59, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	pastDue := time.Date(2026, 11, 8, 23, 59, 59, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	done := time.Date(2026, 11, 8, 12, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	tasks := []Task{
		{ID: "1", OwnerName: "Rina", Title: "线上验收", Due: &due},
		{ID: "2", OwnerName: "Rina", Title: "PD验收", Due: &pastDue},
		{ID: "3", OwnerName: "Rina", Title: "UI验收", Due: &pastDue, Done: &done},
		{ID: "4", OwnerName: "Rina", Title: "未设截止"},
	}
	summary, groups := Aggregate(tasks, "person", now)
	if summary.Scheduled != 3 || summary.Unscheduled != 1 || summary.Due != 2 || summary.OnTime != 1 || summary.OverdueOpen != 1 {
		t.Fatalf("deadline-only summary %+v", summary)
	}
	if len(groups) != 1 || len(groups[0].Tasks) != 4 {
		t.Fatalf("groups %+v", groups)
	}
	byID := map[string]TaskView{}
	for _, item := range groups[0].Tasks {
		byID[item.ID] = item
	}
	if byID["1"].Start != "2026-11-16" || byID["1"].Due != "2026-11-16" || byID["1"].Status != "进行中" {
		t.Fatalf("future deadline-only %#v", byID["1"])
	}
	if byID["2"].Status != "逾期未完成 · 已超 3 天" || byID["3"].Status != "按时完成" || byID["4"].Status != "未排期" {
		t.Fatalf("deadline-only statuses %#v %#v %#v", byID["2"], byID["3"], byID["4"])
	}
}

func TestStatusTextUsesCalendarDays(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	now := time.Date(2026, 11, 11, 23, 0, 0, 0, loc)
	start := time.Date(2026, 11, 1, 1, 0, 0, 0, loc)
	due := time.Date(2026, 11, 8, 23, 0, 0, 0, loc)
	done := time.Date(2026, 11, 10, 1, 0, 0, 0, loc)
	text, tone := status(Task{Start: &start, Due: &due, Done: &done}, now)
	if text != "逾期完成 · 晚 2 天" || tone != "warning" {
		t.Fatalf("late status %s %s", text, tone)
	}
	open, openTone := status(Task{Start: &start, Due: &due}, now)
	if open != "逾期未完成 · 已超 3 天" || openTone != "danger" {
		t.Fatalf("open status %s %s", open, openTone)
	}
}

func names(groups []Group) []string {
	out := make([]string, 0, len(groups))
	for _, group := range groups {
		out = append(out, group.Name)
	}
	return out
}
