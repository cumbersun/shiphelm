package taskengine

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// TestRuleEngineAcceptance provides deterministic, offline input/output cases.
// Run one case with -run 'TestRuleEngineAcceptance/R13'. Expected outputs are
// business fixtures, not calculated by the implementation under test.
func TestRuleEngineAcceptance(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, 9, 10, 8, 0, 0, 0, zone)
	day := func(offset int) *time.Time { v := now.AddDate(0, 0, offset); return &v }
	base := func(status WorkStatus, start, end *time.Time) RuleInput {
		return RuleInput{WorkItemID: "work-item-001", AssigneeUserID: "user-001", Status: status, PlannedStartAt: start, PlannedEndAt: end}
	}
	// Every externally visible RuleOutput field is asserted, including nil values.
	wants := map[string]RuleOutput{
		"R01": {RuleID: "R01", ResultType: ResultCompleted, Urgency: UrgencyNone, ActionCode: ActionNone, Recommendation: "无需处理", Reason: "任务已完成"},
		"R02": {RuleID: "R02", ResultType: ResultBlocked, Urgency: UrgencyRed, ActionRequired: true, ActionCode: ActionResolveBlocker, Recommendation: "请尽快解除阻塞并同步进展", Reason: "评论中存在明确阻塞"},
		"R03": {RuleID: "R03", ResultType: ResultPossibleBlocker, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionConfirmBlocker, Recommendation: "请确认阻塞情况并给出处理计划", Reason: "评论中存在可能阻塞"},
		"R05": {RuleID: "R05", ResultType: ResultConfirmComplete, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionConfirmComplete, Recommendation: "请确认成果并完成任务", Reason: "评论表明任务可能已完成"},
		"R06": {RuleID: "R06", ResultType: ResultActionRequired, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionUpdateSchedule, Recommendation: "请确认并更新任务排期", Reason: "评论中提出了排期调整"},
		"R07": {RuleID: "R07", ResultType: ResultScheduleMissing, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionAddSchedule, Recommendation: "请补充任务开始和截止时间", Reason: "任务尚未完整排期"},
		"R08": {RuleID: "R08", ResultType: ResultNoAction, Urgency: UrgencyGreen, ActionCode: ActionNone, Recommendation: "按计划推进", Reason: "任务尚未到计划开始日"},
		"R09": {RuleID: "R09", ResultType: ResultActionRequired, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionStartTask, Recommendation: "请于今天开始任务", Reason: "已到计划开始日"},
		"R10": {RuleID: "R10", ResultType: ResultActionRequired, Urgency: UrgencyRed, ActionRequired: true, ActionCode: ActionStartOrReschedule, Recommendation: "请立即开始任务或调整排期", Reason: "任务已超过计划开始日"},
		"R11": {RuleID: "R11", ResultType: ResultOnTrack, Urgency: UrgencyGreen, ActionCode: ActionNone, Recommendation: "按计划推进", Reason: "距离截止时间仍有余量"},
		"R12": {RuleID: "R12", ResultType: ResultActionRequired, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionFinishTomorrow, Recommendation: "请确保明天前完成任务", Reason: "任务将于明天截止"},
		"R13": {RuleID: "R13", ResultType: ResultActionRequired, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionFinishToday, Recommendation: "请于今天完成任务", Reason: "任务今天截止"},
		"R14": {RuleID: "R14", ResultType: ResultActionRequired, Urgency: UrgencyRed, ActionRequired: true, ActionCode: ActionUpdateProgress, Recommendation: "请立即同步进展并处理逾期", Reason: "任务已超过计划截止日"},
		"R15": {RuleID: "R15", ResultType: ResultConfirmComplete, Urgency: UrgencyYellow, ActionRequired: true, ActionCode: ActionCloseTask, Recommendation: "请验收并关闭任务", Reason: "任务已进入待验收状态"},
		"R16": {RuleID: "R16", ResultType: ResultConfirmComplete, Urgency: UrgencyRed, ActionRequired: true, ActionCode: ActionCloseTaskNow, Recommendation: "请立即验收并关闭任务", Reason: "待验收任务已超过计划截止日"},
	}
	type testCase struct {
		name      string
		input     RuleInput
		want      RuleOutput
		now       time.Time
		version   string
		wantError string
	}
	var cases []testCase
	add := func(name string, input RuleInput, rule string) {
		want, ok := wants[rule]
		if !ok {
			t.Fatalf("unknown fixture rule %s", rule)
		}
		want.EngineVersion = "task-progress-rules.v1"
		cases = append(cases, testCase{name: name, input: input, want: want, now: now})
	}
	add("R01_已完成无需负责人及排期", RuleInput{WorkItemID: "work-item-001", Status: StatusCompleted}, "R01")
	for _, status := range []WorkStatus{StatusPending, StatusInProgress, StatusPendingReview} {
		for _, missing := range []struct {
			name       string
			start, end *time.Time
		}{
			{"全部缺失", nil, nil}, {"缺开始时间", nil, day(2)}, {"缺截止时间", day(-1), nil},
		} {
			add("R07_"+string(status)+"_"+missing.name, base(status, missing.start, missing.end), "R07")
		}
	}
	for _, tc := range []struct {
		status     WorkStatus
		start, end int
		rule, name string
	}{
		{StatusPending, 1, 2, "R08", "明天开始"}, {StatusPending, 30, 40, "R08", "远期开始"},
		{StatusPending, 0, 2, "R09", "今天开始"}, {StatusPending, -1, 2, "R10", "昨天应开始"},
		{StatusPending, -2, -1, "R10", "开始及截止均逾期"},
		{StatusInProgress, -1, 2, "R11", "后天截止"}, {StatusInProgress, -1, 30, "R11", "远期截止"},
		{StatusInProgress, -1, 1, "R12", "明天截止"}, {StatusInProgress, -1, 0, "R13", "今天截止"},
		{StatusInProgress, -2, -1, "R14", "昨天截止"}, {StatusInProgress, -40, -30, "R14", "长期逾期"},
		{StatusPendingReview, -1, 2, "R15", "未来截止不检查产物"}, {StatusPendingReview, -1, 0, "R15", "今天截止不检查产物"},
		{StatusPendingReview, -2, -1, "R16", "已逾期不检查产物"},
	} {
		add(tc.rule+"_"+tc.name, base(tc.status, day(tc.start), day(tc.end)), tc.rule)
	}
	// Rule priority is independent of the input signal order and schedule.
	signalTypes := []SignalType{SignalExplicitBlocker, SignalPossibleBlocker, SignalClaimedComplete, SignalScheduleChangeRequest}
	rules := []string{"R02", "R03", "R05", "R06"}
	for i, signalType := range signalTypes {
		for _, status := range []WorkStatus{StatusPending, StatusInProgress, StatusPendingReview} {
			if signalType == SignalClaimedComplete && status == StatusPendingReview {
				continue // R05 only applies before the work item reaches pending review.
			}
			input := base(status, nil, nil)
			input.Signals = []Signal{{Type: signalType, State: SignalActive, EvidenceIDs: []string{"comment-001"}}}
			add(rules[i]+"_"+string(status)+"_信号优先于缺排期", input, rules[i])
			cases[len(cases)-1].want.EvidenceIDs = []string{"comment-001"}
		}
		for _, reverse := range []bool{false, true} {
			input := base(StatusInProgress, day(-2), day(-1))
			for _, typ := range signalTypes[i:] {
				input.Signals = append(input.Signals, Signal{Type: typ, State: SignalActive})
			}
			order := "正序"
			if reverse {
				order = "逆序"
				for l, r := 0, len(input.Signals)-1; l < r; l, r = l+1, r-1 {
					input.Signals[l], input.Signals[r] = input.Signals[r], input.Signals[l]
				}
			}
			add(rules[i]+"_多信号及逾期_"+order, input, rules[i])
			if rules[i] == "R03" || rules[i] == "R05" || rules[i] == "R06" {
				cases[len(cases)-1].want.Urgency = UrgencyRed
			}
		}
		input := base(StatusCompleted, nil, nil)
		input.Signals = []Signal{{Type: signalType, State: SignalActive}}
		add("R01_完成优先于_"+string(signalType), input, "R01")
		input = base(StatusInProgress, day(-1), day(2))
		input.Signals = []Signal{{Type: signalType, State: SignalResolved}}
		add("R11_忽略已解决_"+string(signalType), input, "R11")
	}
	// A pending item is overdue after its planned start; an in-progress or
	// pending-review item is overdue after its planned end. Signal rules retain
	// their action and turn red instead of falling through to the field rule.
	for _, signalRule := range []struct {
		rule     string
		typ      SignalType
		statuses []WorkStatus
	}{
		{"R03", SignalPossibleBlocker, []WorkStatus{StatusPending, StatusInProgress, StatusPendingReview}},
		{"R05", SignalClaimedComplete, []WorkStatus{StatusPending, StatusInProgress}},
		{"R06", SignalScheduleChangeRequest, []WorkStatus{StatusPending, StatusInProgress, StatusPendingReview}},
	} {
		for _, status := range signalRule.statuses {
			for _, overdue := range []bool{false, true} {
				start, end := day(-1), day(0)
				name, urgency := "未逾期", UrgencyYellow
				if status == StatusPending {
					start, end = day(0), day(2)
				}
				if overdue {
					name, urgency = "逾期", UrgencyRed
					if status == StatusPending {
						start = day(-1)
					} else {
						end = day(-1)
					}
				}
				input := base(status, start, end)
				input.Signals = []Signal{{Type: signalRule.typ, State: SignalActive}}
				add(signalRule.rule+"_"+string(status)+"_"+name, input, signalRule.rule)
				cases[len(cases)-1].want.Urgency = urgency
			}
		}
	}
	for _, tc := range []struct {
		name       string
		start, end *time.Time
		rule       string
	}{
		{"缺排期", nil, nil, "R07"},
		{"未逾期", day(-1), day(0), "R15"},
		{"逾期", day(-2), day(-1), "R16"},
	} {
		input := base(StatusPendingReview, tc.start, tc.end)
		input.Signals = []Signal{{Type: SignalClaimedComplete, State: SignalActive}}
		add("R05_待完成不再命中_"+tc.name, input, tc.rule)
	}
	for _, sig := range []Signal{{Type: SignalBlockerResolved, State: SignalActive}, {Type: "UNKNOWN", State: SignalActive}, {Type: SignalExplicitBlocker, State: ""}} {
		input := base(StatusInProgress, day(-1), day(2))
		input.Signals = []Signal{sig}
		add("R11_非生效阻塞_"+string(sig.Type)+"_"+string(sig.State), input, "R11")
	}
	for _, tc := range []struct {
		name                        string
		typ                         SignalType
		subject, person, date, text string
		args                        map[string]string
	}{
		{"明确阻塞_仅事项", SignalExplicitBlocker, "接口", "", "", "请尽快解除“接口”阻塞并同步进展", map[string]string{"subject": "接口"}},
		{"明确阻塞_仅联系人", SignalExplicitBlocker, "", "李四", "", "请联系李四解除阻塞并同步进展", map[string]string{"relatedPerson": "李四"}},
		{"明确阻塞_完整参数及去空格", SignalExplicitBlocker, " 接口 ", " 李四 ", " 2026-09-12 ", "请尽快解除“接口”阻塞，联系李四并同步进展", map[string]string{"subject": "接口", "relatedPerson": "李四", "expectedDate": "2026-09-12"}},
		{"可能阻塞_事项", SignalPossibleBlocker, "接口", "", "", "请确认“接口”是否构成阻塞并给出处理计划", map[string]string{"subject": "接口"}},
		{"确认完成_事项", SignalClaimedComplete, "接口", "", "", "请确认“接口”的成果并完成任务", map[string]string{"subject": "接口"}},
		{"调整排期_日期优先", SignalScheduleChangeRequest, "接口", "", "2026-09-12", "请确认并将任务排期更新至 2026-09-12", map[string]string{"subject": "接口", "expectedDate": "2026-09-12"}},
		{"调整排期_仅事项", SignalScheduleChangeRequest, "接口", "", "", "请确认“接口”并更新任务排期", map[string]string{"subject": "接口"}},
		{"明确阻塞_空白参数", SignalExplicitBlocker, " \t", " ", " ", "请尽快解除阻塞并同步进展", nil},
	} {
		input := base(StatusInProgress, day(-1), day(2))
		input.Signals = []Signal{{Type: tc.typ, State: SignalActive, Subject: tc.subject, RelatedPerson: tc.person, ExpectedDate: tc.date, EvidenceIDs: []string{"comment-001", "comment-002"}}}
		rule := map[SignalType]string{SignalExplicitBlocker: "R02", SignalPossibleBlocker: "R03", SignalClaimedComplete: "R05", SignalScheduleChangeRequest: "R06"}[tc.typ]
		add(rule+"_"+tc.name, input, rule)
		last := &cases[len(cases)-1]
		last.want.Recommendation = tc.text
		last.want.ActionArgs = tc.args
		last.want.EvidenceIDs = []string{"comment-001", "comment-002"}
	}
	input := base(StatusInProgress, day(-1), day(2))
	input.Signals = []Signal{{Type: SignalExplicitBlocker, State: SignalActive, EvidenceIDs: []string{"old"}}, {Type: SignalExplicitBlocker, State: SignalActive, EvidenceIDs: []string{"new"}}}
	add("R02_同类型取最后一个ACTIVE信号", input, "R02")
	cases[len(cases)-1].want.EvidenceIDs = []string{"new"}
	// Compare calendar dates in the Shanghai timezone, not elapsed hours.
	for _, tc := range []struct{ name, current, end, rule string }{
		{"今天凌晨已过仍算今天", "2026-09-10T23:59:59+08:00", "2026-09-10T00:00:00+08:00", "R13"},
		{"明天仅差一秒", "2026-09-10T23:59:59+08:00", "2026-09-11T00:00:00+08:00", "R12"},
		{"跨月", "2026-09-30T08:00:00+08:00", "2026-10-01T08:00:00+08:00", "R12"},
		{"跨年", "2026-12-31T08:00:00+08:00", "2027-01-01T08:00:00+08:00", "R12"},
		{"闰年", "2028-02-28T08:00:00+08:00", "2028-02-29T08:00:00+08:00", "R12"},
	} {
		current, err := time.Parse(time.RFC3339, tc.current)
		if err != nil {
			t.Fatal(err)
		}
		end, err := time.Parse(time.RFC3339, tc.end)
		if err != nil {
			t.Fatal(err)
		}
		start := current.AddDate(0, 0, -1)
		add(tc.rule+"_"+tc.name, base(StatusInProgress, &start, &end), tc.rule)
		cases[len(cases)-1].now = current
	}
	add("R11_自定义规则版本", base(StatusInProgress, day(-1), day(2)), "R11")
	cases[len(cases)-1].version = "acceptance.v2"
	cases[len(cases)-1].want.EngineVersion = "acceptance.v2"
	for _, tc := range []struct {
		name    string
		input   RuleInput
		message string
	}{
		{"缺工作项ID", RuleInput{Status: StatusCompleted}, "work item ID is required"},
		{"未知状态", RuleInput{WorkItemID: "w", Status: "cancelled"}, "unsupported work item status \"cancelled\""},
		{"空状态", RuleInput{WorkItemID: "w"}, "unsupported work item status \"\""},
		{"待开始缺负责人", RuleInput{WorkItemID: "w", Status: StatusPending}, "assignee user ID is required for unfinished work item"},
		{"进行中缺负责人", RuleInput{WorkItemID: "w", Status: StatusInProgress}, "assignee user ID is required for unfinished work item"},
		{"待验收缺负责人", RuleInput{WorkItemID: "w", Status: StatusPendingReview}, "assignee user ID is required for unfinished work item"},
	} {
		cases = append(cases, testCase{name: "ERROR_" + tc.name, input: tc.input, now: now, wantError: tc.message})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewRuleEngine(tc.version).Evaluate(tc.input, tc.now)
			encode := func(v any) string {
				data, e := json.Marshal(v)
				if e != nil {
					t.Fatal(e)
				}
				return string(data)
			}
			t.Logf("now=%s\ninput=%s\nexpected=%s\nactual=%s\nexpectedError=%q actualError=%v", tc.now.Format(time.RFC3339), encode(tc.input), encode(tc.want), encode(got), tc.wantError, err)
			if tc.wantError != "" {
				if err == nil || err.Error() != tc.wantError {
					t.Fatalf("error = %v, want %q", err, tc.wantError)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("full output mismatch\nwant: %s\ngot:  %s", encode(tc.want), encode(got))
			}
		})
	}
}
