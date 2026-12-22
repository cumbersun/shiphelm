package taskdelivery

import (
	"strings"
	"time"
)

const shanghaiOffset = 8 * 60 * 60

type Task struct {
	ID               string
	Title            string
	OwnerID          string
	OwnerName        string
	Role             string
	Business         string
	BusinessID       string
	BusinessParentID string
	RequirementID    string
	RequirementNo    string
	RequirementTitle string
	Start            *time.Time
	Due              *time.Time
	Done             *time.Time
}

type Summary struct {
	Total        int      `json:"total"`
	Scheduled    int      `json:"scheduled"`
	ScheduleRate *float64 `json:"scheduleRate"`
	OnTime       int      `json:"onTime"`
	Due          int      `json:"due"`
	OnTimeRate   *float64 `json:"onTimeRate"`
	OverdueOpen  int      `json:"overdueOpen"`
	Unscheduled  int      `json:"unscheduled"`
}

type TaskView struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	OwnerName        string `json:"ownerName"`
	Role             string `json:"role"`
	Business         string `json:"business"`
	RequirementID    string `json:"requirementId"`
	RequirementNo    string `json:"requirementNo"`
	RequirementTitle string `json:"requirementTitle"`
	Start            string `json:"start"`
	Due              string `json:"due"`
	Done             string `json:"done"`
	Status           string `json:"status"`
	Tone             string `json:"tone"`
}

type Group struct {
	Key    string     `json:"key"`
	Name   string     `json:"name"`
	People int        `json:"people"`
	Tasks  []TaskView `json:"tasks"`
	Summary
	seenOwners map[string]struct{}
}

func Range(kind string, now time.Time) (start, end time.Time, ok bool) {
	day := shanghaiDay(now)
	end = day.AddDate(0, 0, 1)
	switch strings.TrimSpace(kind) {
	case "", "30":
		return day.AddDate(0, 0, -30), end, true
	case "90":
		return day.AddDate(0, 0, -90), end, true
	case "quarter":
		month := ((int(day.Month())-1)/3)*3 + 1
		return time.Date(day.Year(), time.Month(month), 1, 0, 0, 0, 0, day.Location()), end, true
	default:
		return time.Time{}, time.Time{}, false
	}
}

func CustomRange(from, to string) (start, end time.Time, ok bool) {
	loc := time.FixedZone("Asia/Shanghai", shanghaiOffset)
	start, startErr := time.ParseInLocation("2006-01-02", strings.TrimSpace(from), loc)
	last, endErr := time.ParseInLocation("2006-01-02", strings.TrimSpace(to), loc)
	if startErr != nil || endErr != nil || last.Before(start) {
		return time.Time{}, time.Time{}, false
	}
	return start, last.AddDate(0, 0, 1), true
}

// Filter keeps tasks whose owner name contains name and whose business is one of businessIDs or a child of one.
func Filter(tasks []Task, name string, businessIDs []string) []Task {
	needle := strings.ToLower(strings.TrimSpace(name))
	businesses := map[string]bool{}
	for _, id := range businessIDs {
		if id = strings.TrimSpace(id); id != "" {
			businesses[id] = true
		}
	}
	if needle == "" && len(businesses) == 0 {
		return tasks
	}
	out := make([]Task, 0, len(tasks))
	for _, task := range tasks {
		if needle != "" && !strings.Contains(strings.ToLower(task.OwnerName), needle) {
			continue
		}
		if len(businesses) > 0 && !businesses[task.BusinessID] && !businesses[task.BusinessParentID] {
			continue
		}
		out = append(out, task)
	}
	return out
}

func Aggregate(tasks []Task, dimension string, now time.Time) (Summary, []Group) {
	summary := summarize(tasks, now)
	buckets := map[string]*Group{}
	order := make([]string, 0)
	for _, task := range tasks {
		key, name := groupKey(task, dimension)
		group, seen := buckets[key]
		if !seen {
			group = &Group{Key: key, Name: name, seenOwners: map[string]struct{}{}}
			buckets[key] = group
			order = append(order, key)
		}
		ownerKey := task.OwnerID
		if ownerKey == "" {
			ownerKey = "unassigned"
		}
		if _, counted := group.seenOwners[ownerKey]; !counted {
			group.seenOwners[ownerKey] = struct{}{}
			group.People++
		}
		group.Tasks = append(group.Tasks, present(task, now))
	}
	groups := make([]Group, 0, len(order))
	for _, key := range order {
		group := buckets[key]
		raw := make([]Task, 0, len(group.Tasks))
		for _, task := range tasks {
			itemKey, _ := groupKey(task, dimension)
			if itemKey == key {
				raw = append(raw, task)
			}
		}
		group.Summary = summarize(raw, now)
		groups = append(groups, *group)
	}
	return summary, groups
}

func SortGroups(groups []Group, key, direction string) {
	desc := strings.EqualFold(direction, "desc")
	less := func(a, b Group) bool {
		av, aok := sortValue(a, key)
		bv, bok := sortValue(b, key)
		if aok != bok {
			return aok
		}
		if av != bv {
			if desc {
				return av > bv
			}
			return av < bv
		}
		return a.Name < b.Name
	}
	for i := 1; i < len(groups); i++ {
		item := groups[i]
		j := i
		for j > 0 && less(item, groups[j-1]) {
			groups[j] = groups[j-1]
			j--
		}
		groups[j] = item
	}
}

func summarize(tasks []Task, now time.Time) Summary {
	summary := Summary{Total: len(tasks)}
	for _, task := range tasks {
		task = normalizeSchedule(task)
		if scheduled(task) {
			summary.Scheduled++
		} else {
			summary.Unscheduled++
		}
		if due(task, now) {
			summary.Due++
		}
		if onTime(task) {
			summary.OnTime++
		}
		if overdueOpen(task, now) {
			summary.OverdueOpen++
		}
	}
	summary.ScheduleRate = rate(summary.Scheduled, summary.Total)
	summary.OnTimeRate = rate(summary.OnTime, summary.Due)
	return summary
}

func present(task Task, now time.Time) TaskView {
	task = normalizeSchedule(task)
	text, tone := status(task, now)
	return TaskView{
		ID: task.ID, Title: task.Title, OwnerName: display(task.OwnerName, "未分配"),
		Role: display(task.Role, "未设置角色"), Business: display(task.Business, "未归属业务线"),
		RequirementID: task.RequirementID, RequirementNo: task.RequirementNo, RequirementTitle: task.RequirementTitle,
		Start: dateText(task.Start), Due: dateText(task.Due), Done: dateText(task.Done),
		Status: text, Tone: tone,
	}
}

func status(task Task, now time.Time) (string, string) {
	task = normalizeSchedule(task)
	if !scheduled(task) {
		if task.Done != nil {
			return "已完成 · 未排期", "neutral"
		}
		return "未排期", "neutral"
	}
	if onTime(task) {
		return "按时完成", "good"
	}
	if task.Done != nil && task.Due != nil {
		return "逾期完成 · 晚 " + itoa(dayGap(*task.Done, *task.Due)) + " 天", "warning"
	}
	if overdueOpen(task, now) {
		return "逾期未完成 · 已超 " + itoa(dayGap(now, *task.Due)) + " 天", "danger"
	}
	return "进行中", "progress"
}

func groupKey(task Task, dimension string) (string, string) {
	switch dimension {
	case "role":
		return fallback(task.Role, "unset-role"), display(task.Role, "未设置角色")
	case "biz":
		return fallback(task.Business, "unset-biz"), display(task.Business, "未归属业务线")
	default:
		return fallback(task.OwnerID, "unassigned"), display(task.OwnerName, "未分配")
	}
}

// 验收/发布类任务前端只填截止日：有计划完成、无开始时，度量侧按单日排期把开始补成截止日。
func normalizeSchedule(task Task) Task {
	if task.Start == nil && task.Due != nil {
		start := *task.Due
		task.Start = &start
	}
	return task
}

func scheduled(task Task) bool { return task.Start != nil && task.Due != nil }
func onTime(task Task) bool {
	return task.Due != nil && task.Done != nil && !shanghaiDay(*task.Done).After(shanghaiDay(*task.Due))
}
func overdueOpen(task Task, now time.Time) bool {
	return task.Due != nil && task.Done == nil && shanghaiDay(*task.Due).Before(shanghaiDay(now))
}
func due(task Task, now time.Time) bool {
	return task.Due != nil && (task.Done != nil || shanghaiDay(*task.Due).Before(shanghaiDay(now)))
}

func rate(part, total int) *float64 {
	if total <= 0 {
		return nil
	}
	value := float64(part) / float64(total)
	return &value
}

func sortValue(group Group, key string) (float64, bool) {
	switch key {
	case "total":
		return float64(group.Total), true
	case "scheduleRate":
		if group.ScheduleRate == nil {
			return 0, false
		}
		return *group.ScheduleRate, true
	case "overdue":
		return float64(group.OverdueOpen), true
	case "unscheduled":
		return float64(group.Unscheduled), true
	default:
		if group.OnTimeRate == nil {
			return 0, false
		}
		return *group.OnTimeRate, true
	}
}

func shanghaiDay(value time.Time) time.Time {
	loc := time.FixedZone("Asia/Shanghai", shanghaiOffset)
	local := value.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

func dayGap(later, earlier time.Time) int {
	days := int(shanghaiDay(later).Sub(shanghaiDay(earlier)).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

func dateText(value *time.Time) string {
	if value == nil {
		return ""
	}
	return shanghaiDay(*value).Format("2006-01-02")
}

func display(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func fallback(value, missing string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return missing
	}
	return value
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
