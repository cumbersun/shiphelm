package bugprogress

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

func TestBugRuleTextExplainsDeadlineAndRepairPolicy(t *testing.T) {
	for _, tt := range []struct{ phase, severity, created, policy, overdue string }{
		{"prod", "blocker", "16:00:00", "立即", "立即"},
		{"prod", "critical", "16:00:00", "1H", "1H"},
		{"prod", "major", "16:00:00", "12H", "12H"},
		{"prod", "trivial", "16:00:00", "24H", "24H"},
		{"test", "blocker", "16:00:00", "2H", "2H"},
		{"test", "major", "16:00:00", "创建当日 24:00", "当日"},
		{"test", "critical", "17:00:00", "创建次日 24:00", "次日"},
		{"test", "minor", "16:00:00", "48H", "48H"},
	} {
		for _, status := range []string{"new", "resolved"} {
			t.Run(tt.phase+tt.severity+status, func(t *testing.T) {
				c := ruleContext()
				c.Status, c.DiscoveryPhase, c.Severity = status, tt.phase, tt.severity
				c.CreatedAt = instant("2026-12-31T" + tt.created + "+08:00")
				r := Evaluate(c, c.CreatedAt)
				if !strings.Contains(r.ReasonText, tt.policy) {
					t.Fatalf("reason must explain repair policy %q: %+v", tt.policy, r)
				}
				if r.Urgency == "YELLOW" && !strings.Contains(r.ActionText, r.DeadlineAt.In(shanghai).Format("2006-01-02 15:04")) {
					t.Fatalf("action must show concrete deadline: %+v", r)
				}
				late := Evaluate(c, r.DeadlineAt.Add(time.Minute))
				if !strings.Contains(late.ActionText, "立即") || (status != "resolved" && !strings.Contains(late.ActionText, tt.overdue)) {
					t.Fatalf("overdue action must be explicit: %+v", late)
				}
				for _, result := range []bugv1.Result{r, late} {
					if utf8.RuneCountInString(result.ActionText) > 30 || utf8.RuneCountInString(result.ReasonText) > 50 {
						t.Fatalf("text exceeds display limit: %+v", result)
					}
					if status == "resolved" && (!strings.Contains(result.ActionText, "回归验证") || !result.ActionParams.RecordVerifiedVersion || !result.ActionParams.ReopenOnFailure || result.ActionParams.VerifyRelease != bugv1.IsOnline(c.DiscoveryPhase)) {
						t.Fatalf("resolved instructions lost: %+v", result)
					}
				}
			})
		}
	}
}

func instant(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return t
}

func ruleContext() bugv1.Context {
	return bugv1.Context{BugID: "bug", WorkItemType: "bug", WorkspaceID: "space", Status: "new", Severity: "major", DiscoveryPhase: "dev", CreatedAt: instant("2026-12-31T16:59:59+08:00"), ProgressRevision: 3, AssigneeUserIDs: []string{"b", "a", "a"}}
}

func TestBugRulesDeadlines(t *testing.T) {
	for _, tt := range []struct{ phase, severity, created, rule, deadline string }{
		{"prod", "blocker", "16:59:59", "B04", "2026-12-31T16:59:00+08:00"},
		{"canary", "critical", "16:59:59", "B05", "2026-12-31T17:59:00+08:00"},
		{"prod", "major", "16:59:59", "B06", "2027-01-01T04:59:00+08:00"},
		{"prod", "minor", "16:59:59", "B07", "2027-01-01T16:59:00+08:00"},
		{"canary", "trivial", "16:59:59", "B07", "2027-01-01T16:59:00+08:00"},
		{"dev", "blocker", "16:59:59", "B08", "2026-12-31T18:59:00+08:00"},
		{"test", "critical", "16:59:59", "B09", "2027-01-01T00:00:00+08:00"},
		{"", "major", "17:00:00", "B10", "2027-01-02T00:00:00+08:00"},
		{"other", "critical", "17:01:00", "B10", "2027-01-02T00:00:00+08:00"},
		{"staging", "minor", "16:59:59", "B11", "2027-01-02T16:59:00+08:00"},
		{"dev", "trivial", "16:59:59", "B11", "2027-01-02T16:59:00+08:00"},
	} {
		t.Run(tt.rule+tt.severity+tt.created, func(t *testing.T) {
			c := ruleContext()
			c.DiscoveryPhase, c.Severity = tt.phase, tt.severity
			c.CreatedAt = instant("2026-12-31T" + tt.created + "+08:00").UTC()
			deadline := instant(tt.deadline)
			for _, delta := range []time.Duration{-time.Minute, 0, time.Minute} {
				if deadline.Add(delta).Before(c.CreatedAt.Truncate(time.Minute)) {
					continue
				}
				r := Evaluate(c, deadline.Add(delta+59*time.Second))
				if r.RuleID != tt.rule || r.DeadlineAt == nil || !r.DeadlineAt.Equal(deadline) || r.CalculationState != bugv1.StateValid {
					t.Fatalf("result=%+v", r)
				}
				want := "RED"
				if delta < 0 {
					want = "YELLOW"
				}
				if r.Urgency != want || (delta < 0) != (r.NextEvaluationAt != nil) {
					t.Fatalf("boundary: %+v", r)
				}
				if len(r.NextHandlerUserIDs) != 2 || r.NextHandlerUserIDs[0] != "a" || r.SourceRevision != 3 {
					t.Fatalf("identity: %+v", r)
				}
				if utf8.RuneCountInString(r.ActionText) > 30 || utf8.RuneCountInString(r.ReasonText) > 50 {
					t.Fatalf("text too long: %+v", r)
				}
			}
		})
	}
}

func TestBugRulesLifecycleAndDataErrors(t *testing.T) {
	c := ruleContext()
	now := instant("2027-01-02T00:00:00+08:00")
	for _, status := range []string{"new", "handling", "reopened", "resolved"} {
		c.Status = status
		c.DiscoveryPhase = "prod"
		r := Evaluate(c, now)
		if r.Urgency != "RED" || r.RuleID != "B06" {
			t.Fatalf("%s: %+v", status, r)
		}
		if status == "resolved" && (!r.ActionParams.VerifyRelease || !r.ActionParams.RecordVerifiedVersion || !r.ActionParams.ReopenOnFailure || r.ActionCode != "VERIFY_AND_CLOSE") {
			t.Fatalf("resolved: %+v", r)
		}
	}
	for _, mutate := range []func(*bugv1.Context){func(c *bugv1.Context) { c.Status = "invalid" }, func(c *bugv1.Context) { c.Severity = "unknown" }, func(c *bugv1.Context) { c.CreatedAt = time.Time{} }, func(c *bugv1.Context) { c.CreatedAt = now.Add(time.Minute) }, func(c *bugv1.Context) { c.Status = "suspended" }, func(c *bugv1.Context) {
		c.Status = "suspended"
		future := now.Add(time.Minute)
		c.LastSuspendedAt = &future
	}} {
		bad := ruleContext()
		mutate(&bad)
		r := Evaluate(bad, now)
		if r.CalculationState != bugv1.StateDataError || r.ErrorCode == "" || r.Urgency != "NONE" || r.ActionRequired || r.NextEvaluationAt != nil {
			t.Fatalf("data error: %+v", r)
		}
	}
	c.Status = "closed"
	c.Severity = "bad"
	c.CreatedAt = time.Time{}
	if r := Evaluate(c, now); r.RuleID != "B01" || r.CalculationState != bugv1.StateRemoved {
		t.Fatalf("closed: %+v", r)
	}
	c.Status = "invalid"
	c.DeletedAt = &now
	if r := Evaluate(c, now); r.RuleID != "B01" {
		t.Fatalf("deleted: %+v", r)
	}
}

func TestBugRulesSuspendedElapsedTime(t *testing.T) {
	c := ruleContext()
	c.Status = "suspended"
	c.Severity = "bad"
	// Suspension uses its own start, even if creation time is absent.
	c.CreatedAt = time.Time{}
	start := instant("2026-10-15T17:20:37.123456+08:00")
	c.LastSuspendedAt = &start
	boundary := start.Add(14 * 24 * time.Hour)
	for _, tt := range []struct {
		name    string
		now     time.Time
		urgency string
	}{
		{"before", boundary.Add(-time.Microsecond), "GREEN"},
		{"exactly fourteen days", boundary, "GREEN"},
		{"strictly after", boundary.Add(time.Microsecond), "YELLOW"},
		{"fourteen days ten minutes", boundary.Add(10 * time.Minute), "YELLOW"},
		{"same instant in UTC", boundary.Add(10 * time.Minute).UTC(), "YELLOW"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Evaluate(c, tt.now)
			if r.CalculationState != bugv1.StateValid || r.Urgency != tt.urgency || r.DeadlineAt != nil || !r.EvaluatedAt.Equal(tt.now) {
				t.Fatalf("suspension: %+v", r)
			}
			if tt.urgency == "GREEN" {
				if r.RuleID != "B02" || r.ActionRequired || r.NextEvaluationAt == nil || !r.NextEvaluationAt.After(boundary) || r.NextEvaluationAt.After(boundary.Add(time.Microsecond)) {
					t.Fatalf("must schedule strictly after the duration boundary: %+v", r)
				}
				if next := Evaluate(c, *r.NextEvaluationAt); next.Urgency != "YELLOW" {
					t.Fatalf("scheduled evaluation must turn yellow: %+v", next)
				}
			} else if r.RuleID != "B03" || !r.ActionRequired || r.NextEvaluationAt != nil {
				t.Fatalf("elapsed suspension must require action without a daily timer: %+v", r)
			}
		})
	}
	// Crossing midnight must not discard the original hours/minutes/seconds.
	midnight := instant("2026-10-29T00:00:00+08:00")
	if r := Evaluate(c, midnight); r.Urgency != "GREEN" {
		t.Fatalf("midnight before boundary: %+v", r)
	}
	later := boundary.Add(time.Hour)
	c.LastSuspendedAt = &later
	if r := Evaluate(c, later); r.RuleID != "B02" {
		t.Fatalf("re-suspended: %+v", r)
	}
	if r := Evaluate(c, later.Add(-time.Microsecond)); r.ErrorCode != "FUTURE_LAST_SUSPENDED_AT" {
		t.Fatalf("future suspension within the same minute: %+v", r)
	}
}

func TestBugRulesStableText(t *testing.T) {
	c := ruleContext()
	a := Evaluate(c, c.CreatedAt.Add(time.Hour))
	b := Evaluate(c, c.CreatedAt.Add(2*time.Hour))
	if a.ActionText != b.ActionText || a.ReasonText != b.ReasonText {
		t.Fatal("clock-only change must not change semantic text")
	}
}
