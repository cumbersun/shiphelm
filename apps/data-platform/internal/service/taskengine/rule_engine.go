package taskengine

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type WorkStatus string

const (
	StatusPending       WorkStatus = "pending"
	StatusInProgress    WorkStatus = "in_progress"
	StatusPendingReview WorkStatus = "pending_review"
	StatusCompleted     WorkStatus = "completed"
)

type SignalType string

const (
	SignalExplicitBlocker       SignalType = "EXPLICIT_BLOCKER"
	SignalPossibleBlocker       SignalType = "POSSIBLE_BLOCKER"
	SignalBlockerResolved       SignalType = "BLOCKER_RESOLVED"
	SignalClaimedComplete       SignalType = "CLAIMED_COMPLETE"
	SignalScheduleChangeRequest SignalType = "SCHEDULE_CHANGE_REQUEST"
)

type SignalState string

const (
	SignalActive   SignalState = "ACTIVE"
	SignalResolved SignalState = "RESOLVED"
)

type ResultType string

const (
	ResultCompleted       ResultType = "COMPLETED"
	ResultBlocked         ResultType = "BLOCKED"
	ResultPossibleBlocker ResultType = "POSSIBLE_BLOCKER"
	ResultConfirmComplete ResultType = "CONFIRM_COMPLETE"
	ResultActionRequired  ResultType = "ACTION_REQUIRED"
	ResultScheduleMissing ResultType = "SCHEDULE_MISSING"
	ResultNoAction        ResultType = "NO_ACTION"
	ResultOnTrack         ResultType = "ON_TRACK"
)

type Urgency string

const (
	UrgencyNone   Urgency = "NONE"
	UrgencyGreen  Urgency = "GREEN"
	UrgencyYellow Urgency = "YELLOW"
	UrgencyRed    Urgency = "RED"
)

type ActionCode string

const (
	ActionNone              ActionCode = "NONE"
	ActionResolveBlocker    ActionCode = "RESOLVE_BLOCKER"
	ActionConfirmBlocker    ActionCode = "CONFIRM_BLOCKER"
	ActionConfirmComplete   ActionCode = "CONFIRM_COMPLETE"
	ActionUpdateSchedule    ActionCode = "UPDATE_SCHEDULE"
	ActionAddSchedule       ActionCode = "ADD_SCHEDULE"
	ActionStartTask         ActionCode = "START_TASK"
	ActionStartOrReschedule ActionCode = "START_OR_RESCHEDULE"
	ActionFinishTomorrow    ActionCode = "FINISH_TOMORROW"
	ActionFinishToday       ActionCode = "FINISH_TODAY"
	ActionUpdateProgress    ActionCode = "UPDATE_PROGRESS"
	ActionCloseTask         ActionCode = "CLOSE_TASK"
	ActionCloseTaskNow      ActionCode = "CLOSE_TASK_NOW"
)

type Signal struct {
	Type          SignalType
	State         SignalState
	Subject       string
	RelatedPerson string
	ExpectedDate  string
	Confidence    float64
	EvidenceIDs   []string
}

type RuleInput struct {
	WorkItemID     string
	AssigneeUserID string
	Status         WorkStatus
	TaskKind       string
	PlannedStartAt *time.Time
	PlannedEndAt   *time.Time
	Signals        []Signal
}

type RuleOutput struct {
	RuleID         string
	EngineVersion  string
	ResultType     ResultType
	Urgency        Urgency
	ActionRequired bool
	ActionCode     ActionCode
	Recommendation string
	Reason         string
	EvidenceIDs    []string
	ActionArgs     map[string]string
}

type RuleEngine struct{ version string }

func NewRuleEngine(version string) *RuleEngine {
	if version == "" {
		version = "task-progress-rules.v1"
	}
	return &RuleEngine{version: version}
}

// Evaluate 按代码顺序命中首条规则：完成 > 阻塞 > 声称完成 > 调整排期 > 属性排期。
// 顺序即业务优先级，不能按规则编号或信号输入顺序重排。R04 产物待回传规则已移除。
// now 由调用方注入，便于日常重算和单元测试使用相同的日期判定方式。
func (engine *RuleEngine) Evaluate(input RuleInput, now time.Time) (RuleOutput, error) {
	if err := validateRuleInput(input); err != nil {
		return RuleOutput{}, err
	}
	output := func(ruleID string, result ResultType, urgency Urgency, required bool, action ActionCode, recommendation, reason string, evidence []string) RuleOutput {
		return RuleOutput{RuleID: ruleID, EngineVersion: engine.version, ResultType: result, Urgency: urgency, ActionRequired: required, ActionCode: action, Recommendation: recommendation, Reason: reason, EvidenceIDs: append([]string(nil), evidence...)}
	}
	if input.Status == StatusCompleted {
		return output("R01", ResultCompleted, UrgencyNone, false, ActionNone, "无需处理", "任务已完成", nil), nil
	}
	today := instantDateInShanghai(now)
	deadlineOnly := input.TaskKind == "operation" && input.PlannedStartAt == nil
	deadline := input.PlannedEndAt
	if input.Status == StatusPending && !deadlineOnly {
		deadline = input.PlannedStartAt
	}
	signalUrgency := UrgencyYellow
	if deadline != nil && calendarDateInShanghai(*deadline).Before(today) {
		signalUrgency = UrgencyRed
	}
	if signal, ok := activeSignal(input.Signals, SignalExplicitBlocker); ok {
		return withSignalArguments(output("R02", ResultBlocked, UrgencyRed, true, ActionResolveBlocker, "请尽快解除阻塞并同步进展", "评论中存在明确阻塞", signal.EvidenceIDs), signal), nil
	}
	if signal, ok := activeSignal(input.Signals, SignalPossibleBlocker); ok {
		return withSignalArguments(output("R03", ResultPossibleBlocker, signalUrgency, true, ActionConfirmBlocker, "请确认阻塞情况并给出处理计划", "评论中存在可能阻塞", signal.EvidenceIDs), signal), nil
	}
	if signal, ok := activeSignal(input.Signals, SignalClaimedComplete); ok && (input.Status == StatusPending || input.Status == StatusInProgress) {
		return withSignalArguments(output("R05", ResultConfirmComplete, signalUrgency, true, ActionConfirmComplete, "请确认成果并完成任务", "评论表明任务可能已完成", signal.EvidenceIDs), signal), nil
	}
	if signal, ok := activeSignal(input.Signals, SignalScheduleChangeRequest); ok {
		return withSignalArguments(output("R06", ResultActionRequired, signalUrgency, true, ActionUpdateSchedule, "请确认并更新任务排期", "评论中提出了排期调整", signal.EvidenceIDs), signal), nil
	}
	if input.PlannedEndAt == nil || (!deadlineOnly && input.PlannedStartAt == nil) {
		recommendation := "请补充任务开始和截止时间"
		if deadlineOnly {
			recommendation = "请补充任务截止时间"
		}
		return output("R07", ResultScheduleMissing, UrgencyYellow, true, ActionAddSchedule, recommendation, "任务尚未完整排期", nil), nil
	}
	end := calendarDateInShanghai(*input.PlannedEndAt)
	if input.Status == StatusPending && !deadlineOnly {
		start := calendarDateInShanghai(*input.PlannedStartAt)
		switch {
		case start.After(today):
			return output("R08", ResultNoAction, UrgencyGreen, false, ActionNone, "按计划推进", "任务尚未到计划开始日", nil), nil
		case start.Equal(today):
			return output("R09", ResultActionRequired, UrgencyYellow, true, ActionStartTask, "请于今天开始任务", "已到计划开始日", nil), nil
		default:
			return output("R10", ResultActionRequired, UrgencyRed, true, ActionStartOrReschedule, "请立即开始任务或调整排期", "任务已超过计划开始日", nil), nil
		}
	}
	if input.Status == StatusInProgress || (input.Status == StatusPending && deadlineOnly) {
		days := int(end.Sub(today).Hours() / 24)
		switch {
		case days > 1:
			return output("R11", ResultOnTrack, UrgencyGreen, false, ActionNone, "按计划推进", "距离截止时间仍有余量", nil), nil
		case days == 1:
			return output("R12", ResultActionRequired, UrgencyYellow, true, ActionFinishTomorrow, "请确保明天前完成任务", "任务将于明天截止", nil), nil
		case days == 0:
			return output("R13", ResultActionRequired, UrgencyYellow, true, ActionFinishToday, "请于今天完成任务", "任务今天截止", nil), nil
		default:
			return output("R14", ResultActionRequired, UrgencyRed, true, ActionUpdateProgress, "请立即同步进展并处理逾期", "任务已超过计划截止日", nil), nil
		}
	}
	if input.Status == StatusPendingReview {
		if end.Before(today) {
			return output("R16", ResultConfirmComplete, UrgencyRed, true, ActionCloseTaskNow, "请立即验收并关闭任务", "待验收任务已超过计划截止日", nil), nil
		}
		return output("R15", ResultConfirmComplete, UrgencyYellow, true, ActionCloseTask, "请验收并关闭任务", "任务已进入待验收状态", nil), nil
	}
	return RuleOutput{}, errors.New("no task progress rule matched")
}

func withSignalArguments(output RuleOutput, signal Signal) RuleOutput {
	args := make(map[string]string, 3)
	if value := strings.TrimSpace(signal.Subject); value != "" {
		args["subject"] = value
	}
	if value := strings.TrimSpace(signal.RelatedPerson); value != "" {
		args["relatedPerson"] = value
	}
	if value := strings.TrimSpace(signal.ExpectedDate); value != "" {
		args["expectedDate"] = value
	}
	if len(args) == 0 {
		return output
	}
	output.ActionArgs = args
	subject, person, expectedDate := args["subject"], args["relatedPerson"], args["expectedDate"]
	switch output.ActionCode {
	case ActionResolveBlocker:
		if subject != "" {
			output.Recommendation = fmt.Sprintf("请尽快解除“%s”阻塞并同步进展", subject)
		}
		if person != "" {
			if subject != "" {
				output.Recommendation = fmt.Sprintf("请尽快解除“%s”阻塞，联系%s并同步进展", subject, person)
			} else {
				output.Recommendation = fmt.Sprintf("请联系%s解除阻塞并同步进展", person)
			}
		}
	case ActionConfirmBlocker:
		if subject != "" {
			output.Recommendation = fmt.Sprintf("请确认“%s”是否构成阻塞并给出处理计划", subject)
		}
	case ActionConfirmComplete:
		if subject != "" {
			output.Recommendation = fmt.Sprintf("请确认“%s”的成果并完成任务", subject)
		}
	case ActionUpdateSchedule:
		if expectedDate != "" {
			output.Recommendation = fmt.Sprintf("请确认并将任务排期更新至 %s", expectedDate)
		} else if subject != "" {
			output.Recommendation = fmt.Sprintf("请确认“%s”并更新任务排期", subject)
		}
	}
	return output
}

func validateRuleInput(input RuleInput) error {
	if input.WorkItemID == "" {
		return errors.New("work item ID is required")
	}
	switch input.Status {
	case StatusCompleted:
		return nil
	case StatusPending, StatusInProgress, StatusPendingReview:
		if input.AssigneeUserID == "" {
			return errors.New("assignee user ID is required for unfinished work item")
		}
	default:
		return fmt.Errorf("unsupported work item status %q", input.Status)
	}
	return nil
}

// activeSignal 取输入中最后一个同类型 ACTIVE 信号，不在此合并冲突或推断解除关系。
func activeSignal(signals []Signal, signalType SignalType) (Signal, bool) {
	for index := len(signals) - 1; index >= 0; index-- {
		if signals[index].Type == signalType && signals[index].State == SignalActive {
			return signals[index], true
		}
	}
	return Signal{}, false
}
