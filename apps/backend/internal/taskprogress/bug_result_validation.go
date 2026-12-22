package taskprogress

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/google/uuid"
)

func ValidateBugResult(bugID string, r bugv1.ResultRequest) error {
	invalid := func(message string) error { return fmt.Errorf("%w: %s", ErrInvalidResult, message) }
	if r.BugID != bugID || r.SourceRevision < 1 || r.EngineGeneration < 1 || r.SourceRevision != r.Result.SourceRevision || strings.TrimSpace(r.CalculationID) == "" || r.ContextFetchedAt.IsZero() || r.Result.EvaluatedAt.IsZero() {
		return invalid("invalid result envelope")
	}
	for _, id := range []string{r.BugID, r.WorkspaceID} {
		if _, err := uuid.Parse(id); err != nil {
			return invalid("invalid subject or workspace")
		}
	}
	switch r.TriggerCause {
	case bugv1.CauseCreated, bugv1.CauseFieldChanged, bugv1.CauseDeleted, bugv1.CauseDeadline, bugv1.CauseSuspendedDay, bugv1.CauseScan, bugv1.CauseInitialize, bugv1.CauseReplay:
	default:
		return invalid("unknown trigger cause")
	}
	v := r.Result
	if v.NextHandlerUserIDs == nil || strings.TrimSpace(v.RuleVersion) == "" || utf8.RuneCountInString(v.ActionText) > 30 || utf8.RuneCountInString(v.ReasonText) > 50 {
		return invalid("invalid result fields")
	}
	for _, id := range v.NextHandlerUserIDs {
		if _, err := uuid.Parse(id); err != nil {
			return invalid("invalid handler")
		}
	}
	if v.NextEvaluationAt != nil && !v.NextEvaluationAt.After(v.EvaluatedAt) {
		return invalid("next evaluation must be in the future")
	}
	switch v.CalculationState {
	case bugv1.StateValid:
		if v.RuleID == "" || v.ErrorCode != "" || v.ReasonText == "" {
			return invalid("invalid valid result")
		}
		if v.ActionRequired {
			if v.ResultType != "ACTION_REQUIRED" || (v.Urgency != "RED" && v.Urgency != "YELLOW") || v.ActionCode == "" || v.ActionCode == "NONE" || v.ActionText == "" {
				return invalid("invalid actionable result")
			}
		} else if v.ResultType != "NO_ACTION" || v.Urgency != "GREEN" || v.ActionText != "" || v.ActionCode != "NONE" {
			return invalid("invalid no-action result")
		}
	case bugv1.StateDataError, bugv1.StateRemoved:
		if v.ActionRequired || v.Urgency != "NONE" || v.ActionText != "" || v.ActionCode != "NONE" || v.DeadlineAt != nil || v.NextEvaluationAt != nil || v.ResultType != "" {
			return invalid("invalid non-business result")
		}
		if v.CalculationState == bugv1.StateDataError && v.ErrorCode == "" {
			return invalid("missing data error")
		}
		if v.CalculationState == bugv1.StateRemoved && (v.ErrorCode != "" || v.RuleID != "B01") {
			return invalid("invalid removed result")
		}
	default:
		return invalid("unsupported calculation state")
	}
	return nil
}

func bugSemanticHash(r bugv1.Result) string {
	// Exclude observation clocks, source versions and timers; include stable
	// business sources and absolute repair deadline. A -> B -> A remains valid.
	r.EvaluatedAt = time.Time{}
	r.SourceRevision = 0
	r.NextEvaluationAt = nil
	r.RuleVersion = ""
	r.RuleID = ""
	r.NextHandlerUserIDs = bugv1.CanonicalIDs(r.NextHandlerUserIDs)
	return bugJSONHash(r)
}

func bugRequestHash(r bugv1.ResultRequest) string {
	r.Result.NextHandlerUserIDs = bugv1.CanonicalIDs(r.Result.NextHandlerUserIDs)
	return bugJSONHash(r)
}

func bugJSONHash(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func bugAbeeEligible(r bugv1.Result) bool {
	return r.CalculationState == bugv1.StateValid
}

// Only unchanged, overdue, non-suspended Bugs receive daily reminders. The
// actual publication receipt, rather than a scan or enqueue time, counts the day.
func bugDailyReminderDue(r bugv1.Result, publishedAt *time.Time) bool {
	if !bugAbeeEligible(r) || r.Sources["status"] == "suspended" || r.Urgency != "RED" ||
		r.DeadlineAt == nil || r.EvaluatedAt.Before(*r.DeadlineAt) || publishedAt == nil || publishedAt.IsZero() {
		return false
	}
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	local := r.EvaluatedAt.In(zone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	return !local.Before(day.Add(8*time.Hour)) && publishedAt.Before(day)
}
