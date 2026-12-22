package logic

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"gateai_aicp/apps/backend/internal/repo"
)

var abeeTodoDateExpression = regexp.MustCompile(`今天|明天|后天|下周|本周|周[一二三四五六日天]|星期|月底|月末|(?:^|[^0-9])\d{4}[-年/]\d{1,2}(?:[^0-9]|$)`)
var abeeTodoUnparsedTime = regexp.MustCompile(abeeTodoDateExpression.String() + `|截止|之前`)
var abeeTodoClockLike = regexp.MustCompile(`[0-9]{1,3}[:：][0-9]{1,3}`)
var abeeTodoTimeOfDay = regexp.MustCompile(`上午|下午|中午|晚上|凌晨|早上|傍晚|[0-2]?\d[:：][0-5]\d|[一二三四五六七八九十0-9]{1,3}点`)
var abeeTodoRelativeBoundary = regexp.MustCompile(`^(前|后|之|起|内|到|至|或|不|截止|最迟)|之前|以后|以前|不晚于|最迟|或者|截至|截止`)
var abeeTodoConditional = regexp.MustCompile(`上线后|确认后|审批后|验收后|部署后|发布后|通过后|收到后|完成后|如果|等[^，。；]{1,30}再|待[^，。；]{1,30}再`)

// PlanAbeeTodoReviewedRun turns a validated review into a frozen creation
// intent. It refuses semantic fields that still need official-object or
// condition verification, and only resolves unambiguous date expressions.
// This is a pure plan; callers must recheck sources and group membership before
// SubmitReviewedRun and again before a remote Lark create.
func PlanAbeeTodoReviewedRun(evidence AbeeTodoEvidence, review AbeeTodoReview, input AbeeTodoAgentRunInput) ([]repo.AbeeTodoSubmission, error) {
	recognizedAt := review.RecognizedAt
	if evidence.parts == nil || evidence.ChatID == "" || evidence.MembershipGeneration < 1 ||
		!review.Ready || (len(review.Accepted) == 0 && len(review.ApprovedTaskUpdates) == 0) || recognizedAt.IsZero() ||
		strings.TrimSpace(input.Environment) == "" || strings.TrimSpace(input.AppID) == "" ||
		!validAbeeTodoRunInput(input) || !validAbeeTodoReviewDigest(review.ResultDigest) {
		return nil, fmt.Errorf("Abee TODO plan requires ready reviewed evidence and exact run scope")
	}
	windowEnd, err := time.Parse(time.RFC3339, evidence.WindowEnd)
	if err != nil || recognizedAt.Before(windowEnd) {
		return nil, fmt.Errorf("Abee TODO review predates its evidence window")
	}
	editing := input.SourceEditMessageID != ""
	if editing && (len(evidence.Sources) != 1 || evidence.Sources[0].Handle != input.SourceEditMessageID || evidence.Sources[0].UpperMessageID != "") {
		return nil, fmt.Errorf("source edit plan requires its single original source")
	}
	if input.DebugCreateDelay != 0 && (input.RunKind != "debug" || input.Environment != "test" || !validAbeeQCDuration(input.DebugCreateDelay) || editing) {
		return nil, fmt.Errorf("accelerated creation delay requires the test rolling review path")
	}
	if input.RunKind == "debug" && !editing && input.DebugCreateDelay == 0 {
		if input.DebugCreateAfter.IsZero() || !input.DebugCreateAfter.After(windowEnd) ||
			!input.DebugCreateAfter.After(recognizedAt) || input.DebugCreateAfter.Sub(windowEnd) > time.Hour {
			return nil, fmt.Errorf("Abee TODO debug requires a validated short creation window after review")
		}
	} else if input.DebugCreateDelay == 0 && !input.DebugCreateAfter.IsZero() {
		return nil, fmt.Errorf("Abee TODO formal run cannot use debug creation time")
	}
	sources := make(map[string]AbeeTodoEvidenceSource, len(evidence.Sources))
	for _, source := range evidence.Sources {
		sources[source.Handle] = source
	}
	seen := map[string]bool{}
	plan := make([]repo.AbeeTodoSubmission, 0, len(review.Accepted))
	for _, candidate := range review.Accepted {
		source, ok := sources[candidate.SourceHandle]
		if !ok || source.UpperMessageID != "" || source.Version == "" ||
			strings.TrimSpace(candidate.CandidateHandle) == "" || seen[candidate.CandidateHandle] ||
			candidate.Decision != "create" || strings.TrimSpace(candidate.Action) == "" ||
			strings.TrimSpace(candidate.EvidenceQuote) == "" || candidate.SourceSenderOpenID != source.SenderOpenID {
			return nil, fmt.Errorf("Abee TODO candidate requires source or identity reconciliation")
		}
		if err := validateAbeeTodoBotDefaultOwner(evidence, candidate); err != nil {
			return nil, abeeTodoPlanSourceError(source.Handle, err)
		}
		if candidate.DeadlineResource != nil {
			if !candidate.reviewedDeadlineResource {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("image deadline requires independent review"))
			}
			if err := validateAbeeTodoDeadlineResource(evidence, candidate); err != nil {
				return nil, abeeTodoPlanSourceError(source.Handle, err)
			}
		}
		if candidate.DeadlineSource != nil {
			if editing || !candidate.reviewedDeadlineSource {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("deadline correction requires first-creation independent review"))
			}
			if err := validateAbeeTodoDeadlineSource(evidence, candidate); err != nil {
				return nil, abeeTodoPlanSourceError(source.Handle, err)
			}
		}
		createdAt, err := time.Parse(time.RFC3339, source.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("Abee TODO source has invalid creation time: %w", err)
		}
		deadlineSource := createdAt
		if editing && strings.TrimSpace(candidate.DueText) != "" {
			deadlineSource, err = time.Parse(time.RFC3339, source.UpdatedAt)
			if err != nil || !deadlineSource.After(createdAt) || deadlineSource.After(recognizedAt) {
				return nil, fmt.Errorf("edited explicit deadline requires its actual source edit time")
			}
		}
		businessParts := abeeTodoBusinessTextParts(source.ContentJSON)
		businessParts = abeeTodoReviewedNumberedActionParts(businessParts, candidate, review)
		deadlineParts := abeeTodoCandidateDeadlineParts(abeeTodoCandidateConditionParts(businessParts, candidate, review), candidate)
		if candidate.DeadlineScopeQuote != "" {
			if !candidate.reviewedDeadlineScope || !abeeTodoDeadlineScopeMatchesQuote(candidate.DeadlineScopeQuote, candidate.EvidenceQuote) {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("deadline scope has no independent review"))
			}
			deadlineParts = []string{candidate.DeadlineScopeQuote}
		}
		var dueDate string
		var dueAt *time.Time
		var deadlineErr error
		if review.SchemaVersion == "2" && candidate.Deadline == nil {
			return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("structured deadline declaration is missing"))
		}
		if candidate.Deadline != nil {
			// Schema 2 agents own language interpretation. Never rescan the prose
			// to overturn their independently reviewed deadline declaration.
			dueDate, dueAt, deadlineErr = abeeTodoReviewedDeadline(candidate)
		} else {
			// Legacy persisted receipts retain their original deadline semantics.
			dueDate, dueAt, deadlineErr = abeeTodoDeadline(candidate.DueText, deadlineSource, deadlineParts)
		}
		var blockers []string
		object, objectVerified := review.verifiedObjects[candidate.CandidateHandle]
		followup, hasFollowup := review.referenceFollowups[candidate.CandidateHandle]
		followupValid := hasFollowup && followup.Source == source.Handle && followup.Version == source.Version && followup.Author == source.SenderOpenID && followup.Reference == candidate.ObjectReference && candidate.ObjectReference != ""

		if candidate.ObjectReference != "" && !followupValid && (!objectVerified || object.Source != source.Handle || object.Version != source.Version ||
			object.Author != source.SenderOpenID || object.Reference != candidate.ObjectReference || object.CheckedAt.IsZero()) {
			blockers = append(blockers, "object_reference_unverified")
		}
		if candidate.Execution != nil && (!candidate.reviewedExecution || candidate.Execution.Status != "ready") {
			blockers = append(blockers, "execution_not_independently_ready")
		}
		if candidate.ConditionText != "" {
			blockers = append(blockers, "execution_condition_unverified")
		}
		if deadlineErr != nil {
			code := "deadline_unresolved"
			for _, part := range businessParts {
				if abeeTodoTimeOfDay.MatchString(part) {
					code = "time_of_day_unsupported"
				}
			}
			blockers = append(blockers, code)
		}
		if len(blockers) > 0 {
			return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("Abee TODO candidate blocked: %s", strings.Join(blockers, ",")))
		}
		seen[candidate.CandidateHandle] = true
		grounded := false
		for _, part := range evidence.parts[source.Handle] {
			if strings.Contains(part, candidate.EvidenceQuote) {
				grounded = true
			}
		}
		if !grounded {
			return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("Abee TODO candidate quote is no longer grounded"))
		}
		conditionParts, handoffErr := abeeTodoHandoffConditionParts(evidence, candidate, review, businessParts)
		if handoffErr != nil {
			return nil, abeeTodoPlanSourceError(source.Handle, handoffErr)
		}
		conditionParts = abeeTodoCandidateConditionParts(conditionParts, candidate, review)
		for _, part := range conditionParts {
			if candidate.Execution == nil && abeeTodoConditional.MatchString(part) {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("Abee TODO source has an unresolved execution condition"))
			}
		}
		assignee := ""
		var owners []string
		switch candidate.AssigneeKind {
		case "absent":
			if candidate.AssigneeRef != "" || candidate.AssigneeOpenID != "" || len(candidate.AssigneeRefs) > 0 || len(candidate.AssigneeOpenIDs) > 0 {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("Abee TODO candidate has contradictory default assignee"))
			}
		case "mention":
			resolved, ownerErr := abeeTodoCandidateOwners(evidence, candidate)
			if ownerErr == nil && len(resolved) > 0 {
				assignee = resolved[0]
			}
			if ownerErr != nil || assignee == "" || assignee != candidate.AssigneeOpenID || (len(candidate.AssigneeRefs) > 0 && (!candidate.reviewedOwners || !abeeTodoSameRefs(resolved, candidate.AssigneeOpenIDs))) {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("Abee TODO assignee is not a verified source mention"))
			}
			if len(candidate.AssigneeRefs) > 0 {
				owners = resolved
			}
		default:
			return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("Abee TODO assignee is unresolved"))
		}
		schedule, err := PrepareAbeeTodoSchedule(createdAt, recognizedAt, source.SenderOpenID, assignee, dueDate)
		if err != nil {
			return nil, err
		}
		if input.RunKind == "daily" && !editing {
			schedule.CreateAfter, err = abeeTodoReviewedBatchCreateAfter(evidence, input, recognizedAt)
			if err != nil {
				return nil, err
			}
		}
		if input.RunKind == "debug" && !editing {
			schedule.CreateAfter = input.DebugCreateAfter
			if input.DebugCreateDelay != 0 {
				schedule.CreateAfter = recognizedAt.Add(input.DebugCreateDelay)
			}
		}
		description := ""
		if objectVerified {
			description = "来源引用：" + object.Reference
		} else if followupValid {
			description = "跟进原链接（平台对象未核实，未关联平台记录）：" + followup.Reference + "\n原话：" + readableAbeeTodoMentionText(candidate.EvidenceQuote, source.Mentions)
		}
		if dueAt == nil && abeeTodoDateBefore.MatchString(strings.TrimSpace(candidate.DueText)) {
			description = strings.TrimSpace(description + "\n截止原文：" + candidate.DueText + "（按该日期全天截止）")
		}
		if candidate.DependencyQuote != "" {
			description = strings.TrimSpace(description + "\n工作衔接（任务已安排，执行仍按以下顺序）：" + readableAbeeTodoMentionText(candidate.DependencyQuote, source.Mentions))
		}
		var supplementSourceIDs []string
		if len(candidate.Supplements) > 0 {
			if !candidate.reviewedSupplements {
				return nil, abeeTodoPlanSourceError(source.Handle, fmt.Errorf("supplements require independent review"))
			}
			if err := validateAbeeTodoSupplements(evidence, candidate); err != nil {
				return nil, abeeTodoPlanSourceError(source.Handle, err)
			}
			for _, supplement := range candidate.Supplements {
				supplementSourceIDs = append(supplementSourceIDs, supplement.SourceHandle)
				s := sources[supplement.SourceHandle]
				description = strings.TrimSpace(description + "\n补充原文：" + readableAbeeTodoMentionText(supplement.Quote, s.Mentions))
			}
		}
		plan = append(plan, repo.AbeeTodoSubmission{SupplementSourceIDs: supplementSourceIDs, EvidenceQuote: candidate.EvidenceQuote, DeferredCandidates: abeeTodoDeferredReceipts(evidence, review), CandidateHandle: candidate.CandidateHandle, Item: repo.AbeeTodoItem{
			Environment: input.Environment, AppID: input.AppID, ChatID: evidence.ChatID,
			SourceMessageID: source.Handle, SourceVersion: source.Version,
			MembershipGeneration: evidence.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID,
			Summary: readableAbeeTodoMentionText(strings.TrimSpace(candidate.Action), source.Mentions), Description: description, AssigneeOpenID: schedule.AssigneeOpenID, AssigneeOpenIDs: repo.AbeeTodoOwners(owners),
			ObjectType: object.Type, ObjectID: object.ID, ObjectReference: object.Reference,
			ObjectVerifiedAt: abeeTodoObjectCheckedAt(object, objectVerified),
			DueDate:          schedule.DueDate, DueAt: dueAt, RecognizedAt: recognizedAt, CreateAfter: schedule.CreateAfter,
		}})
	}
	return plan, nil
}

func abeeTodoPlanSourceError(source string, cause error) error {
	return &abeeTodoSourceContractError{SourceHandle: source, Code: "PLAN_SOURCE_CONTRACT_INVALID", Message: cause.Error()}
}

var abeeTodoBusinessURL = regexp.MustCompile(`https?://[^\s<>，。；！？、（）【】]+`)

var abeeTodoListMarker = regexp.MustCompile(`(?:^|[ \t\r\n：:；;])([1-9][0-9]?)(?:[、．)）]|\.[ \t]+)`)

// Scope only a complete, sequential list whose every item has an independently
// reviewed quote. Preserve its introduction, including shared dates/conditions.
// Uncovered text, alternatives and ambiguous numbering keep the full source.
func abeeTodoReviewedNumberedActionParts(parts []string, candidate AbeeTodoExtractCandidate, review AbeeTodoReview) []string {
	quotes := map[string]bool{}
	clean := func(s string) string { return strings.Trim(s, " \t\r\n。；;") }
	for _, c := range append(append([]AbeeTodoExtractCandidate(nil), review.Accepted...), review.DeferredCandidates...) {
		if c.SourceHandle == candidate.SourceHandle {
			quotes[clean(c.EvidenceQuote)] = true
		}
	}
	out := append([]string(nil), parts...)
	for i, part := range parts {
		if strings.Contains(part, "或") || strings.Contains(part, "还是") || strings.Contains(part, "要么") {
			continue
		}
		markers := abeeTodoListMarker.FindAllStringSubmatchIndex(part, -1)
		if len(markers) < 2 {
			continue
		}
		selected, complete := "", true
		for j, marker := range markers {
			if part[marker[2]:marker[3]] != fmt.Sprint(j+1) {
				complete = false
				break
			}
			end := len(part)
			if j+1 < len(markers) {
				end = markers[j+1][0]
			}
			clause := clean(part[marker[1]:end])
			numbered := clean(part[marker[2]:end])
			if !quotes[clause] && !quotes[numbered] {
				complete = false
				break
			}
			if clean(candidate.EvidenceQuote) == clause || clean(candidate.EvidenceQuote) == numbered {
				if selected != "" {
					complete = false
					break
				}
				selected = clause
			}
		}
		if complete && selected != "" {
			out[i] = part[:markers[0][2]] + selected
		}
	}
	return out
}

func abeeTodoCandidateDeadlineParts(parts []string, candidate AbeeTodoExtractCandidate) []string {
	if candidate.DueText == "" || !strings.Contains(candidate.EvidenceQuote, candidate.DueText) {
		return parts
	}
	for _, part := range parts {
		if strings.Contains(part, "或") || strings.Contains(part, "还是") || strings.Contains(part, "要么") {
			return parts
		}
	}
	// Use a complete authored paragraph/list clause, never an arbitrary substring
	// that could crop out another clock. The independent reviewer still sees the
	// full message; message-wide execution conditions remain checked below.
	for _, part := range parts {
		for _, clause := range strings.FieldsFunc(part, func(r rune) bool { return r == '；' || r == ';' || r == '\n' }) {
			if strings.TrimSpace(clause) == strings.TrimSpace(candidate.EvidenceQuote) {
				return []string{clause}
			}
		}
	}
	return parts
}

// Deadline/condition checks inspect authored text, not image UUIDs, filenames,
// mention identities or URL paths. Quote and object-reference grounding still
// use the complete original frozen evidence.
func abeeTodoBusinessTextParts(content string) []string {
	var body any
	if json.Unmarshal([]byte(content), &body) != nil {
		return nil // Evidence freezing already rejects malformed source JSON.
	}
	var parts []string
	var walk func(any)
	walk = func(value any) {
		switch value := value.(type) {
		case []any:
			for _, child := range value {
				walk(child)
			}
		case map[string]any:
			for _, key := range []string{"title", "text"} {
				if text, ok := value[key].(string); ok {
					parts = append(parts, abeeTodoBusinessURL.ReplaceAllString(text, ""))
				}
			}
			for key, child := range value {
				if key != "title" && key != "text" {
					walk(child)
				}
			}
		}
	}
	walk(body)
	return parts
}

func validAbeeTodoRunInput(input AbeeTodoAgentRunInput) bool {
	return (input.RunKind == "daily" && input.DebugRunID == "") ||
		(input.RunKind == "debug" && input.Environment == "test" && strings.TrimSpace(input.DebugRunID) != "")
}

func validAbeeTodoReviewDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

var abeeTodoWeekday = regexp.MustCompile(`(本|这|下)?(?:周|星期)([一二三四五六日天])`)
var abeeTodoDateBefore = regexp.MustCompile(`^(今天|明天|后天|(?:本|这|下)?(?:周|星期)[一二三四五六日天]|[0-9]{4}-[0-9]{2}-[0-9]{2})(?:之前|以前|前)(.*)$`)
var abeeTodoDurationPrefix = regexp.MustCompile(`^(?:的)?[一二三四五六七八九十两几0-9]+(?:个)?(?:小时|分钟|秒|天|日|周|星期|月|年)`)

// A clause explicitly saying no deadline was supplied is not an unresolved
// positive deadline. Keep all dates, clocks and surrounding qualifications.
// Require a clause boundary so double negation cannot erase a requirement.
var abeeTodoNoDeadlineClause = regexp.MustCompile(`(^|[，。；;,:：\s])(?:(?:没有|没)(?:明确|写明|约定|指定|设置|设定|写)?|(?:未|不)(?:明确|写明|约定|指定|设置|设定|写))截止(?:日期|时间|期限)?`)

func abeeTodoDueDate(raw string, sourceCreated time.Time, parts []string) (string, error) {
	raw = strings.TrimSpace(raw)
	for _, part := range parts {
		if abeeTodoTimeOfDay.MatchString(part) || abeeTodoClockLike.MatchString(part) {
			return "", fmt.Errorf("Abee TODO source has time-of-day detail not represented by a date-only task")
		}
	}
	if raw == "" {
		for _, part := range parts {
			if abeeTodoUnparsedTime.MatchString(abeeTodoNoDeadlineClause.ReplaceAllString(part, "${1}")) {
				return "", fmt.Errorf("Abee TODO source has a time expression but no reviewed deadline")
			}
		}
		return "", nil
	}
	grounded := false
	for _, part := range parts {
		if strings.Contains(part, raw) {
			grounded = true
			break
		}
	}
	if !grounded {
		return "", fmt.Errorf("Abee TODO deadline is absent from source")
	}
	// Product rule: a named day followed by 前/之前/以前 is due on that
	// whole day. Keep the original quote; only date resolution is normalized.
	// Explicit clocks and competing dates retain their existing guards.
	if match := abeeTodoDateBefore.FindStringSubmatch(raw); match != nil {
		suffix := strings.TrimSpace(match[2])
		if abeeTodoUnparsedTime.MatchString(suffix) || abeeTodoTimeOfDay.MatchString(suffix) ||
			abeeTodoCalendarDate.MatchString(suffix) || abeeTodoRelativeBoundary.MatchString(suffix) || abeeTodoDurationPrefix.MatchString(suffix) {
			return "", fmt.Errorf("Abee TODO day boundary has an unresolved qualifier or range")
		}
		normalized := make([]string, 0, len(parts))
		for _, part := range parts {
			remainder := strings.ReplaceAll(strings.ReplaceAll(part, raw, ""), match[1], "")
			if abeeTodoUnparsedTime.MatchString(remainder) || abeeTodoCalendarDate.MatchString(remainder) || abeeTodoClockLike.MatchString(remainder) {
				return "", fmt.Errorf("Abee TODO day boundary has another unresolved deadline")
			}
			normalized = append(normalized, strings.ReplaceAll(part, raw, match[1]))
		}
		return abeeTodoDueDate(match[1], sourceCreated, normalized)
	}
	day := sourceCreated.In(abeeDailyZone)
	switch raw {
	case "今天":
		return day.Format(time.DateOnly), nil
	case "明天":
		return day.AddDate(0, 0, 1).Format(time.DateOnly), nil
	case "后天":
		return day.AddDate(0, 0, 2).Format(time.DateOnly), nil
	}
	if match := abeeTodoWeekday.FindStringSubmatch(raw); len(match) > 0 && match[0] == raw {
		for _, part := range parts {
			for _, location := range abeeTodoWeekday.FindAllStringIndex(part, -1) {
				prefix := strings.TrimSpace(part[:location[0]])
				if part[location[0]:location[1]] != raw ||
					strings.HasSuffix(prefix, "上") || strings.HasSuffix(prefix, "下") ||
					strings.HasSuffix(prefix, "每") || strings.HasSuffix(prefix, "每个") || strings.HasSuffix(prefix, "每逢") ||
					abeeTodoRelativeBoundary.MatchString(strings.TrimSpace(part[location[1]:])) {
					return "", fmt.Errorf("Abee TODO weekday deadline has an unresolved qualifier or range")
				}
			}
			remainder := strings.ReplaceAll(strings.ReplaceAll(part, raw, ""), "截止", "")
			if abeeTodoUnparsedTime.MatchString(remainder) {
				return "", fmt.Errorf("Abee TODO weekday deadline has another unresolved date")
			}
		}
		weekday := map[string]int{"一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "日": 0, "天": 0}[match[2]]
		days := (weekday - int(day.Weekday()) + 7) % 7
		if match[1] != "" {
			// Explicit week qualifiers use Monday-based weeks. An unqualified
			// weekday means the next occurrence, including the source day.
			days = (weekday+6)%7 - (int(day.Weekday())+6)%7
			if match[1] == "下" {
				days += 7
			}
		}
		return day.AddDate(0, 0, days).Format(time.DateOnly), nil
	}
	// Models may retain the contiguous action after an explicit relative
	// day (for example 明天补齐截图). Resolve its sole leading day token,
	// but never discard a clock, range, negation or deadline boundary.
	for _, relative := range []struct {
		text string
		days int
	}{{"今天", 0}, {"明天", 1}, {"后天", 2}} {
		if strings.HasPrefix(raw, relative.text) {
			remainder := strings.TrimSpace(strings.TrimPrefix(raw, relative.text))
			if remainder != "" && !abeeTodoUnparsedTime.MatchString(remainder) &&
				!abeeTodoRelativeBoundary.MatchString(remainder) {
				return day.AddDate(0, 0, relative.days).Format(time.DateOnly), nil
			}
		}
	}
	date, err := time.Parse(time.DateOnly, raw)
	if err != nil || date.Format(time.DateOnly) != raw {
		return "", fmt.Errorf("Abee TODO deadline requires verified date resolution")
	}
	return raw, nil
}

type abeeTodoReviewedSubmissionStore interface {
	SubmitReviewedRun(context.Context, string, string, string, string, string, []repo.AbeeTodoSubmission) ([]repo.AbeeTodoItem, error)
}

// SubmitAbeeTodoReviewedWindow repeats live source and membership checks before
// accepting a deterministic plan. Recognition time comes from the durable
// review receipt, so a slow model/read or replay cannot move the PRD batch.
func SubmitAbeeTodoReviewedWindow(ctx context.Context, membership abeeTodoMembershipReader,
	sources abeeTodoSourceReader, store abeeTodoReviewedSubmissionStore,
	evidence AbeeTodoEvidence, review AbeeTodoReview, runID string,
	input AbeeTodoAgentRunInput, now func() time.Time) ([]repo.AbeeTodoItem, error) {
	if input.SourceEditMessageID != "" {
		return nil, fmt.Errorf("source edit review cannot submit new Task intents")
	}
	if store == nil || sources == nil || membership == nil || now == nil ||
		strings.TrimSpace(runID) == "" || input.MembershipMaxAge <= 0 {
		return nil, fmt.Errorf("Abee TODO submission requires store, readers, run and clock")
	}
	if review.AlreadyReviewed {
		return nil, nil
	}
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, input)
	if err != nil {
		return nil, err
	}
	updates, err := PlanAbeeTodoTaskUpdates(evidence, review, input)
	if err != nil {
		return nil, err
	}
	evidenceDigest, err := evidence.Digest()
	if err != nil {
		return nil, err
	}
	if err := RequireAbeeTodoGroupGeneration(ctx, membership, input.Environment, input.AppID, evidence, now(), input.MembershipMaxAge); err != nil {
		return nil, err
	}
	if err := RequireAbeeTodoSourceFreshness(ctx, sources, evidence); err != nil {
		return nil, err
	}
	if err := RequireAbeeTodoResourceFreshness(ctx, evidence); err != nil {
		return nil, err
	}
	if err := RequireAbeeTodoGroupGeneration(ctx, membership, input.Environment, input.AppID, evidence, now(), input.MembershipMaxAge); err != nil {
		return nil, err
	}
	if len(updates) > 0 {
		writer, ok := store.(interface {
			SubmitReviewedRunWithSupplements(context.Context, string, string, string, string, string, []repo.AbeeTodoSubmission, []repo.AbeeTodoSupplementSubmission) ([]repo.AbeeTodoItem, error)
		})
		if !ok {
			return nil, fmt.Errorf("supplement submission requires atomic durable mutation support")
		}
		return writer.SubmitReviewedRunWithSupplements(ctx, runID, input.Environment, input.AppID, evidenceDigest, review.ResultDigest, plan, updates)
	}
	return store.SubmitReviewedRun(ctx, runID, input.Environment, input.AppID, evidenceDigest, review.ResultDigest, plan)
}

var abeeTodoPreciseRelative = regexp.MustCompile(`^(今天|明天|后天)(?:的)?(?:(中午)|(?:(上午|下午))?([0-1]?[0-9]|2[0-3])[:：]([0-5][0-9]))(?:之前|以前|前)?(.*)$`)

var abeeTodoPreciseCalendar = regexp.MustCompile(`^((?:[0-9]{4}年)?[0-9]{1,2}月[0-9]{1,2}日|[0-9]{4}-[0-9]{2}-[0-9]{2})(?:的)?(?:(中午)|(?:(上午|下午))?([0-1]?[0-9]|2[0-3])[:：]([0-5][0-9]))(?:之前|以前|前)?(.*)$`)
var abeeTodoCalendarDate = regexp.MustCompile(`(?:[0-9]{4}年)?[0-9]{1,2}月[0-9]{1,2}日|[0-9]{4}-[0-9]{2}-[0-9]{2}`)

// Only an explicit noon or numeric clock becomes a timestamp. Vague periods
// stay unresolved; another time expression is never silently discarded.
func abeeTodoDeadline(raw string, sent time.Time, parts []string) (string, *time.Time, error) {
	raw = strings.TrimSpace(raw)
	compact := func(value string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, value)
	}
	preciseRaw := compact(raw)
	match := abeeTodoPreciseRelative.FindStringSubmatch(preciseRaw)
	calendar := false
	if match == nil {
		match = abeeTodoPreciseCalendar.FindStringSubmatch(preciseRaw)
		calendar = match != nil
	}
	if match == nil {
		day, err := abeeTodoDueDate(raw, sent, parts)
		return day, nil, err
	}
	grounded := false
	for _, part := range parts {
		part = compact(part)
		if strings.Contains(part, preciseRaw) {
			grounded = true
		}
		// 多个独立事项可重复同一明确期限；不同时间仍留在 remainder 中拒绝。
		remainder := strings.ReplaceAll(part, preciseRaw, "")
		// A repeated same-day label (e.g. today's report due today at 18:00)
		// is not a second deadline. Competing clocks and different days remain.
		remainder = strings.ReplaceAll(remainder, match[1], "")
		// Other concrete dates/clocks can make attribution ambiguous. Bare
		// boundaries in background prose (e.g. a previously resolved issue)
		// are not competing deadlines for this grounded numeric clock.
		if abeeTodoTimeOfDay.MatchString(remainder) || abeeTodoCalendarDate.MatchString(remainder) || abeeTodoDateExpression.MatchString(remainder) {
			return "", nil, fmt.Errorf("Abee TODO deadline has another unresolved clock")
		}
	}
	if !grounded || abeeTodoUnparsedTime.MatchString(match[6]) || abeeTodoCalendarDate.MatchString(match[6]) || abeeTodoTimeOfDay.MatchString(match[6]) || abeeTodoRelativeBoundary.MatchString(match[6]) {
		return "", nil, fmt.Errorf("Abee TODO exact deadline is not unambiguous and grounded")
	}
	hour, minute := 12, 0
	if match[2] == "" {
		if _, err := fmt.Sscanf(match[4]+":"+match[5], "%d:%d", &hour, &minute); err != nil {
			return "", nil, fmt.Errorf("Abee TODO exact deadline has invalid clock")
		}
		switch match[3] {
		case "上午":
			if hour >= 12 {
				return "", nil, fmt.Errorf("Abee TODO morning period conflicts with clock")
			}
		case "下午":
			if hour < 1 || hour > 18 {
				return "", nil, fmt.Errorf("Abee TODO afternoon period conflicts with clock")
			}
			if hour < 12 {
				hour += 12
			}
			if hour > 18 {
				return "", nil, fmt.Errorf("Abee TODO afternoon period conflicts with clock")
			}
		}
	}
	days := map[string]int{"今天": 0, "明天": 1, "后天": 2}[match[1]]
	day := sent.In(abeeDailyZone).AddDate(0, 0, days)
	if calendar {
		token := match[1]
		layout := time.DateOnly
		if strings.Contains(token, "月") {
			layout = "2006年1月2日"
			// A yearless explicit calendar date keeps the source year; never silently
			// roll a missed date into next year.
			if !strings.Contains(token, "年") {
				token = fmt.Sprintf("%d年%s", sent.In(abeeDailyZone).Year(), token)
			}
		}
		var err error
		day, err = time.ParseInLocation(layout, token, abeeDailyZone)
		if err != nil {
			return "", nil, fmt.Errorf("Abee TODO exact deadline has invalid calendar date")
		}
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, abeeDailyZone)
	return day.Format(time.DateOnly), &at, nil
}

func abeeTodoObjectCheckedAt(object abeeTodoVerifiedObject, verified bool) *time.Time {
	if !verified {
		return nil
	}
	return &object.CheckedAt
}

func abeeTodoDeferredReceipts(e AbeeTodoEvidence, r AbeeTodoReview) []repo.AbeeTodoCandidateReceipt {
	var out []repo.AbeeTodoCandidateReceipt
	for _, c := range r.DeferredCandidates {
		for _, source := range e.Sources {
			if source.Handle == c.SourceHandle {
				out = append(out, repo.AbeeTodoCandidateReceipt{SourceMessageID: source.Handle, SourceVersion: source.Version, EvidenceQuote: c.EvidenceQuote, CandidateHandle: c.CandidateHandle})
			}
		}
	}
	return out
}

// Only remove an independently deferred, complete sibling clause. Keep
// introductory and message-wide conditions; never crop arbitrary substrings.
func abeeTodoCandidateConditionParts(parts []string, c AbeeTodoExtractCandidate, r AbeeTodoReview) []string {
	if len(r.DeferredCandidates) == 0 {
		return parts
	}
	clean := func(s string) string { return strings.Trim(s, " \t\r\n。；;") }
	var out []string
	for _, part := range parts {
		clauses := strings.FieldsFunc(part, func(ch rune) bool { return ch == '\n' || ch == '；' || ch == ';' })
		for _, clause := range clauses {
			drop := false
			for _, pending := range r.DeferredCandidates {
				if pending.SourceHandle == c.SourceHandle && clean(clause) == clean(pending.EvidenceQuote) && !strings.Contains(c.EvidenceQuote, clean(clause)) {
					drop = true
					break
				}
			}
			if !drop {
				out = append(out, clause)
			}
		}
	}
	return out
}
