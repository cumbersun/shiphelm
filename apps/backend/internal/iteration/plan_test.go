package iteration_test

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/iteration"
)

func TestBuildSprintPlan_Week(t *testing.T) {
	tpl, err := iteration.GetTypeTemplate(iteration.TypeWeek)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.ExecutionDuration != 6 {
		t.Fatalf("execution_duration=%d want 6", tpl.ExecutionDuration)
	}
	if tpl.NextOverlapWorkingDays != 1 {
		t.Fatalf("next_overlap_working_days=%d want 1", tpl.NextOverlapWorkingDays)
	}
	// 2026-07-27 is Monday → 6 个工作日结束于下周一 2026-08-03
	start, err := iteration.ParseDate("2026-07-27")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := iteration.BuildSprintPlan(tpl, start, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := iteration.FormatDate(plan.StartDate); got != "2026-07-27" {
		t.Fatalf("start=%s", got)
	}
	if got := iteration.FormatDate(plan.EndDate); got != "2026-08-03" {
		t.Fatalf("end=%s want 2026-08-03 (6 working days Mon→next Mon)", got)
	}
	next := iteration.NextSprintStart(plan.EndDate, tpl.NextOverlapWorkingDays)
	if got := iteration.FormatDate(next); got != "2026-08-03" {
		t.Fatalf("next start=%s want 2026-08-03 (overlap 1 working day)", got)
	}
	if len(plan.Phases) == 0 {
		t.Fatal("expected phases")
	}
}

func TestNextSprintStart(t *testing.T) {
	end, _ := iteration.ParseDate("2026-08-03") // Monday
	if got := iteration.FormatDate(iteration.NextSprintStart(end, 0)); got != "2026-08-04" {
		t.Fatalf("overlap0 next=%s want 2026-08-04 (Tue)", got)
	}
	if got := iteration.FormatDate(iteration.NextSprintStart(end, 1)); got != "2026-08-03" {
		t.Fatalf("overlap1 next=%s want 2026-08-03 (same Mon)", got)
	}
}

func TestCountOverlapWorkingDays(t *testing.T) {
	a0, _ := iteration.ParseDate("2026-07-27")
	a1, _ := iteration.ParseDate("2026-08-03")
	b0, _ := iteration.ParseDate("2026-08-03")
	b1, _ := iteration.ParseDate("2026-08-10")
	if got := iteration.CountOverlapWorkingDays(a0, a1, b0, b1); got != 1 {
		t.Fatalf("boundary overlap=%d want 1", got)
	}
	c0, _ := iteration.ParseDate("2026-08-04")
	if got := iteration.CountOverlapWorkingDays(a0, a1, c0, b1); got != 0 {
		t.Fatalf("no overlap=%d want 0", got)
	}
}

func TestBuildSprintPlan_OptionalEndOverridesTemplate(t *testing.T) {
	tpl, err := iteration.GetTypeTemplate(iteration.TypeBiweek)
	if err != nil {
		t.Fatal(err)
	}
	start, err := iteration.ParseDate("2026-07-20")
	if err != nil {
		t.Fatal(err)
	}
	// 模板默认 10 个工作日；灵活型缩短执行期末到周五。
	customEnd, _ := iteration.ParseDate("2026-07-24")
	plan, err := iteration.BuildSprintPlan(tpl, start, &customEnd)
	if err != nil {
		t.Fatal(err)
	}
	if got := iteration.FormatDate(plan.EndDate); got != "2026-07-24" {
		t.Fatalf("end=%s want 2026-07-24", got)
	}
	// retrospective: relative_to=sprint_end, offset=1 → 下一工作日
	var retro *iteration.PhaseDates
	for i := range plan.Phases {
		if plan.Phases[i].Key == "retrospective" {
			retro = &plan.Phases[i]
			break
		}
	}
	if retro == nil {
		t.Fatal("expected retrospective phase")
	}
	if got := iteration.FormatDate(retro.StartDate); got != "2026-07-27" {
		t.Fatalf("retrospective start=%s want 2026-07-27 (next working day after custom end)", got)
	}
}

func TestBuildSprintPlan_RejectWeekendStart(t *testing.T) {
	tpl, err := iteration.GetTypeTemplate(iteration.TypeBiweek)
	if err != nil {
		t.Fatal(err)
	}
	sat, _ := iteration.ParseDate("2026-07-25")
	if _, err := iteration.BuildSprintPlan(tpl, sat, nil); err == nil {
		t.Fatal("expected error for weekend start")
	}
}

func TestDatesOverlap(t *testing.T) {
	a0, _ := iteration.ParseDate("2026-07-01")
	a1, _ := iteration.ParseDate("2026-07-10")
	b0, _ := iteration.ParseDate("2026-07-10")
	b1, _ := iteration.ParseDate("2026-07-20")
	if !iteration.DatesOverlap(a0, a1, b0, b1) {
		t.Fatal("inclusive overlap on boundary")
	}
	c0, _ := iteration.ParseDate("2026-07-11")
	if iteration.DatesOverlap(a0, a1, c0, b1) {
		t.Fatal("should not overlap")
	}
}

func TestAddWorkingDays(t *testing.T) {
	fri, _ := iteration.ParseDate("2026-07-24")
	next := iteration.AddWorkingDays(fri, 1)
	if next.Weekday() != time.Monday {
		t.Fatalf("got %s", next.Weekday())
	}
}

func TestDisplayName(t *testing.T) {
	if got := iteration.DisplayName(iteration.TypeWeek, 3); got != "Week3" {
		t.Fatalf("got %s", got)
	}
	if got := iteration.DisplayName(iteration.TypeBiweek, 2); got != "Sprint2" {
		t.Fatalf("got %s", got)
	}
}

func TestInferSequence(t *testing.T) {
	// 技术方案示例：2026-07-20 → biweek Sprint15（含周末的自然日位）
	start, err := iteration.ParseDate("2026-07-20")
	if err != nil {
		t.Fatal(err)
	}
	if got := iteration.InferSequence(iteration.TypeBiweek, start); got != 15 {
		t.Fatalf("biweek got %d want 15", got)
	}
	if got := iteration.InferSequence(iteration.TypeWeek, start); got != 29 {
		t.Fatalf("week got %d want 29", got)
	}
	jan1, _ := iteration.ParseDate("2026-01-01")
	if got := iteration.InferSequence(iteration.TypeBiweek, jan1); got != 1 {
		t.Fatalf("jan1 biweek got %d want 1", got)
	}
}

func TestNextAutoSequence(t *testing.T) {
	start, _ := iteration.ParseDate("2026-07-20")
	// 库中无数据 → 日历兜底
	if got := iteration.NextAutoSequence(iteration.TypeBiweek, start, 0, false); got != 15 {
		t.Fatalf("empty db got %d want 15", got)
	}
	// 库中已有 → max+1
	if got := iteration.NextAutoSequence(iteration.TypeBiweek, start, 14, true); got != 15 {
		t.Fatalf("with db got %d want 15", got)
	}
	if got := iteration.NextAutoSequence(iteration.TypeBiweek, start, 20, true); got != 21 {
		t.Fatalf("with db max20 got %d want 21", got)
	}
}
