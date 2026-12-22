package iteration

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	TypeWeek   = "week"
	TypeBiweek = "biweek"

	RelativeSprintStart = "sprint_start"
	RelativeSprintEnd   = "sprint_end"

	CategoryExecution = "execution"
	SourceAuto        = "auto"
	SourceManual      = "manual"
)

//go:embed template.yaml
var templateYAML []byte

type PhaseTemplate struct {
	Key        string `yaml:"key" json:"key"`
	Name       string `yaml:"name" json:"name"`
	Category   string `yaml:"category" json:"category"`
	RelativeTo string `yaml:"relative_to" json:"relativeTo"`
	Offset     int    `yaml:"offset" json:"offset"`
	Duration   int    `yaml:"duration" json:"duration"`
}

type TypeTemplate struct {
	ExecutionDuration int `yaml:"execution_duration" json:"executionDuration"`
	// NextOverlapWorkingDays 连续铺排时，下一档执行期起点相对上一档结束日允许重叠的工作日数。
	// 0（默认）：下一档 = 上一档结束日的下一个工作日（不重叠）。
	// 1：下一档起点 = 上一档结束日（闭区间共用一天，如周一~下周一 / 下周一~下下周一）。
	NextOverlapWorkingDays int             `yaml:"next_overlap_working_days" json:"nextOverlapWorkingDays"`
	Phases                 []PhaseTemplate `yaml:"phases" json:"phases"`
}

type TemplateFile map[string]TypeTemplate

var (
	templateOnce sync.Once
	templateData TemplateFile
	templateErr  error
)

func LoadTemplate() (TemplateFile, error) {
	templateOnce.Do(func() {
		templateData = TemplateFile{}
		templateErr = yaml.Unmarshal(templateYAML, &templateData)
	})
	return templateData, templateErr
}

func GetTypeTemplate(iterationType string) (TypeTemplate, error) {
	all, err := LoadTemplate()
	if err != nil {
		return TypeTemplate{}, err
	}
	key := strings.TrimSpace(strings.ToLower(iterationType))
	tpl, ok := all[key]
	if !ok {
		return TypeTemplate{}, fmt.Errorf("unsupported iteration type %q", iterationType)
	}
	if tpl.ExecutionDuration <= 0 {
		return TypeTemplate{}, fmt.Errorf("invalid execution_duration for type %q", iterationType)
	}
	if tpl.NextOverlapWorkingDays < 0 {
		return TypeTemplate{}, fmt.Errorf("next_overlap_working_days must be >= 0 for type %q", iterationType)
	}
	if tpl.NextOverlapWorkingDays >= tpl.ExecutionDuration {
		return TypeTemplate{}, fmt.Errorf("next_overlap_working_days must be < execution_duration for type %q", iterationType)
	}
	return tpl, nil
}

func DisplayName(iterationType string, sequence int) string {
	switch strings.TrimSpace(strings.ToLower(iterationType)) {
	case TypeWeek:
		return fmt.Sprintf("Week%d", sequence)
	default:
		return fmt.Sprintf("Sprint%d", sequence)
	}
}

// FormatListDisplayName 列表/筛选项展示名：year + name；name 已带年份前缀时不重复拼接。
func FormatListDisplayName(year int, name string) string {
	name = strings.TrimSpace(name)
	if year <= 0 {
		return name
	}
	yearStr := strconv.Itoa(year)
	if strings.HasPrefix(name, yearStr) {
		return name
	}
	if name == "" {
		return yearStr
	}
	return yearStr + name
}

// FormatGroupDisplayName 视图分组组头展示名：year + name +（M.D～M.D）；缺日期时退化为列表展示名。
func FormatGroupDisplayName(year int, name string, startDate, endDate time.Time) string {
	display := FormatListDisplayName(year, name)
	if display == "" || startDate.IsZero() || endDate.IsZero() {
		return display
	}
	return fmt.Sprintf("%s（%d.%d～%d.%d）", display, startDate.Month(), startDate.Day(), endDate.Month(), endDate.Day())
}

func NormalizeType(iterationType string) (string, error) {
	switch strings.TrimSpace(strings.ToLower(iterationType)) {
	case TypeWeek:
		return TypeWeek, nil
	case TypeBiweek:
		return TypeBiweek, nil
	default:
		return "", fmt.Errorf("unsupported iteration type %q", iterationType)
	}
}

func IsWorkingDay(d time.Time) bool {
	wd := d.Weekday()
	return wd != time.Saturday && wd != time.Sunday
}

// AddWorkingDays moves n working days from start (n can be negative).
// n=0 returns start (even if weekend — caller should normalize start if needed).
// For n>0: advances forward by n working days (exclusive of start as day 0 for offset semantics).
// Offset semantics in template: offset -1 from sprint_start = 1 working day before start.
func AddWorkingDays(start time.Time, n int) time.Time {
	d := dateOnly(start)
	if n == 0 {
		return d
	}
	step := 1
	if n < 0 {
		step = -1
		n = -n
	}
	moved := 0
	for moved < n {
		d = d.AddDate(0, 0, step)
		if IsWorkingDay(d) {
			moved++
		}
	}
	return d
}

// SpanWorkingDays returns inclusive range of `duration` working days starting at startDay.
func SpanWorkingDays(startDay time.Time, duration int) (time.Time, time.Time, error) {
	if duration <= 0 {
		return time.Time{}, time.Time{}, fmt.Errorf("duration must be > 0")
	}
	start := dateOnly(startDay)
	if duration == 1 {
		return start, start, nil
	}
	end := AddWorkingDays(start, duration-1)
	return start, end, nil
}

func NextWorkingDayAfter(d time.Time) time.Time {
	return AddWorkingDays(dateOnly(d), 1)
}

// NextSprintStart 按模板重叠配置推算连续铺排的下一档执行期起点。
// overlapWorkingDays=0 → 结束日的下一工作日；=1 → 仍落在结束日（与上一档共用一天）。
func NextSprintStart(previousEnd time.Time, overlapWorkingDays int) time.Time {
	if overlapWorkingDays < 0 {
		overlapWorkingDays = 0
	}
	return AddWorkingDays(dateOnly(previousEnd), 1-overlapWorkingDays)
}

// CountOverlapWorkingDays 统计两段闭区间执行期相交的工作日数；无相交返回 0。
func CountOverlapWorkingDays(aStart, aEnd, bStart, bEnd time.Time) int {
	a0, a1 := dateOnly(aStart), dateOnly(aEnd)
	b0, b1 := dateOnly(bStart), dateOnly(bEnd)
	if a1.Before(b0) || b1.Before(a0) {
		return 0
	}
	lo, hi := a0, a1
	if b0.After(lo) {
		lo = b0
	}
	if b1.Before(hi) {
		hi = b1
	}
	count := 0
	for d := lo; !d.After(hi); d = d.AddDate(0, 0, 1) {
		if IsWorkingDay(d) {
			count++
		}
	}
	return count
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func ParseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("date is required")
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q", s)
	}
	return t, nil
}

func FormatDate(t time.Time) string {
	return dateOnly(t).Format("2006-01-02")
}

// InferSequence 按全年自然日位推算迭代序号（含周末，符合 Scrum 周序）。
// 仅在该 (year, iteration_type) 下库中尚无未删除记录时作为 auto 取号兜底；
// 库中已有数据时仍取未删除最大 sequence + 1，不要用本函数覆盖。
//
//	week:   从当年 1 月 1 日起每 7 个自然日一档 → (yearDay-1)/7 + 1
//	biweek: 从当年 1 月 1 日起每 14 个自然日一档 → (yearDay-1)/14 + 1
//
// 例：2026-07-20（yearDay=201）→ biweek sequence=15（与技术方案 Preview 示例一致）。
func InferSequence(iterationType string, startDate time.Time) int {
	d := dateOnly(startDate)
	doy := d.YearDay() // 1..365/366，已含周末
	switch strings.TrimSpace(strings.ToLower(iterationType)) {
	case TypeWeek:
		return (doy-1)/7 + 1
	default: // biweek
		return (doy-1)/14 + 1
	}
}

// NextAutoSequence 生成 auto 路径下一档序号。
// hasExisting=true 表示该年该类型库中（或本批已占用）已有序号，此时用 maxSequence+1；
// 否则用 InferSequence 按全年日历位兜底（年中上线场景）。
func NextAutoSequence(iterationType string, startDate time.Time, maxSequence int, hasExisting bool) int {
	if hasExisting {
		next := maxSequence + 1
		if next <= 0 {
			return 1
		}
		return next
	}
	return InferSequence(iterationType, startDate)
}
