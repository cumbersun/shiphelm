package bugprogress

import (
	"fmt"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

const RuleVersion = "bug-progress-rules.v1"

var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

// Evaluate only uses Bug source fields. Comments, task kinds and AI outputs do
// not participate. Observation clocks never appear in semantic text or sources.
func Evaluate(c bugv1.Context, now time.Time) bugv1.Result {
	now = now.In(shanghai)
	if c.Status != "suspended" {
		now = now.Truncate(time.Minute)
	}
	r := bugv1.Result{RuleVersion: RuleVersion, SourceRevision: c.ProgressRevision,
		EvaluatedAt: now.UTC(), NextHandlerUserIDs: bugv1.CanonicalIDs(c.AssigneeUserIDs),
		Urgency: "NONE", ActionCode: "NONE", Sources: map[string]string{"status": c.Status}}
	if c.DeletedAt != nil || c.Status == "closed" {
		r.RuleID, r.CalculationState = "B01", bugv1.StateRemoved
		return r
	}
	dataError := func(code string) bugv1.Result {
		r.CalculationState, r.ErrorCode = bugv1.StateDataError, code
		return r
	}
	switch c.Status {
	case "new", "handling", "reopened", "resolved", "suspended":
	default:
		return dataError("INVALID_STATUS")
	}
	r.CalculationState = bugv1.StateValid
	if c.Status == "suspended" {
		if c.LastSuspendedAt == nil || c.LastSuspendedAt.IsZero() {
			return dataError("MISSING_LAST_SUSPENDED_AT")
		}
		start := c.LastSuspendedAt.In(shanghai)
		if start.After(now) {
			return dataError("FUTURE_LAST_SUSPENDED_AT")
		}
		r.Sources["lastSuspendedAt"] = c.LastSuspendedAt.UTC().Format(time.RFC3339Nano)
		boundary := start.Add(14 * 24 * time.Hour)
		if !now.After(boundary) {
			// Strictly after 14 days; PostgreSQL persists timestamps at microsecond precision.
			next := boundary.Add(time.Microsecond).UTC()
			r.NextEvaluationAt = &next
			r.RuleID, r.ResultType, r.Urgency, r.ReasonText = "B02", "NO_ACTION", "GREEN", "挂起未超过两周"
		} else {
			r.RuleID, r.ResultType, r.Urgency, r.ActionRequired = "B03", "ACTION_REQUIRED", "YELLOW", true
			r.ActionCode, r.ActionText, r.ReasonText = "CONFIRM_SCHEDULE", "请确认处理时间", "已挂起超过两周"
		}
		return r
	}
	priority := bugv1.Priority(c.Severity)
	if priority == "" {
		return dataError("INVALID_SEVERITY")
	}
	if c.CreatedAt.IsZero() {
		return dataError("MISSING_CREATED_AT")
	}
	created := c.CreatedAt.In(shanghai).Truncate(time.Minute)
	if created.After(now) {
		return dataError("FUTURE_CREATED_AT")
	}
	online := bugv1.IsOnline(c.DiscoveryPhase)
	r.Sources["severity"], r.Sources["priority"], r.Sources["discoveryPhase"] = c.Severity, priority, c.DiscoveryPhase
	r.Sources["createdAt"] = c.CreatedAt.UTC().Format(time.RFC3339Nano)
	var deadline time.Time
	var repairLimit string
	if online {
		switch priority {
		case "P0":
			r.RuleID, deadline = "B04", created
			r.ReasonText = "线上 P0 须立即修复并关闭"
		case "P1":
			r.RuleID, deadline = "B05", created.Add(time.Hour)
			repairLimit = "1H"
		case "P2":
			r.RuleID, deadline = "B06", created.Add(12*time.Hour)
			repairLimit = "12H"
		default:
			r.RuleID, deadline = "B07", created.Add(24*time.Hour)
			repairLimit = "24H"
		}
	} else {
		switch priority {
		case "P0":
			r.RuleID, deadline = "B08", created.Add(2*time.Hour)
			repairLimit = "2H"
		case "P1", "P2":
			if created.Hour() < 17 {
				r.RuleID, deadline = "B09", localDay(created).AddDate(0, 0, 1)
				r.ReasonText = "线下 P1/P2，17:00 前创建，须在创建当日 24:00 前修复并关闭"
			} else {
				r.RuleID, deadline = "B10", localDay(created).AddDate(0, 0, 2)
				r.ReasonText = "线下 P1/P2，17:00 及以后创建，须在创建次日 24:00 前修复并关闭"
			}
		default:
			r.RuleID, deadline = "B11", created.Add(48*time.Hour)
			repairLimit = "48H"
		}
	}
	if repairLimit != "" {
		phase := "线下"
		if online {
			phase = "线上"
		}
		r.ReasonText = fmt.Sprintf("%s %s 须在创建后 %s 内修复并关闭", phase, priority, repairLimit)
	}
	deadline = deadline.UTC()
	r.DeadlineAt = &deadline
	r.ResultType, r.ActionRequired, r.Urgency = "ACTION_REQUIRED", true, "YELLOW"
	r.ActionCode, r.ActionText = "FIX_AND_CLOSE", deadline.In(shanghai).Format("2006-01-02 15:04")+"前修复并关闭"
	if !now.Before(deadline) {
		r.Urgency, r.ActionText = "RED", "请立即修复并关闭"
		switch {
		case repairLimit != "":
			r.ActionText = fmt.Sprintf("已超 %s 修复时长，立即修复并关闭", repairLimit)
		case r.RuleID == "B09":
			r.ActionText = "已超当日修复要求，立即修复并关闭"
		case r.RuleID == "B10":
			r.ActionText = "已超次日修复要求，立即修复并关闭"
		}
	} else {
		r.NextEvaluationAt = &deadline
	}
	if c.Status == "resolved" {
		r.ActionCode, r.ActionText = "VERIFY_AND_CLOSE", deadline.In(shanghai).Format("2006-01-02 15:04")+"前回归验证并关闭"
		if r.Urgency == "RED" {
			r.ActionText = "请立即回归验证，通过后关闭"
		}
		r.ActionParams = bugv1.ActionParams{VerifyRelease: online, RecordVerifiedVersion: true, ReopenOnFailure: true}
	}
	return r
}

func localDay(t time.Time) time.Time {
	t = t.In(shanghai)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, shanghai)
}
