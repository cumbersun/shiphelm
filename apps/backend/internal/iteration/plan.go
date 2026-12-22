package iteration

import (
	"fmt"
	"time"
)

type PhaseDates struct {
	Key       string
	Name      string
	Category  string
	StartDate time.Time
	EndDate   time.Time
}

type SprintPlan struct {
	StartDate time.Time
	EndDate   time.Time
	Phases    []PhaseDates
}

// BuildSprintPlan 按模板围绕执行期起点展开一档迭代日历。
//
// 执行期结束日（sprint end）解析规则（灵活型与模板型共用同一入口，最通用）：
//   - optionalEnd 非空且有效：直接采用该日（手动创建可指定窗口）；
//   - 否则：按模板 ExecutionDuration 工作日推断 end = AddWorkingDays(start, duration-1)。
//
// RelativeSprintEnd 阶段以最终确定的 EndDate 为锚点，因此传入 optionalEnd 时
//（如回顾阶段）会随真实执行期末偏移，而不会仍挂在模板默认时长上。
// auto preview/batch 传 nil；手动 Create 在客户端给了 endDate 时传入。
func BuildSprintPlan(tpl TypeTemplate, sprintStart time.Time, optionalEnd *time.Time) (SprintPlan, error) {
	start := dateOnly(sprintStart)
	if !IsWorkingDay(start) {
		return SprintPlan{}, fmt.Errorf("开始日期必须是工作日（当前为 %s）", FormatDate(start))
	}

	// 灵活型：有入参 end 则用之；否则按模板工作日时长推断。
	var end time.Time
	if optionalEnd != nil && !optionalEnd.IsZero() {
		end = dateOnly(*optionalEnd)
		if end.Before(start) {
			return SprintPlan{}, fmt.Errorf("结束日期不能早于开始日期")
		}
	} else {
		end = AddWorkingDays(start, tpl.ExecutionDuration-1)
	}

	phases := make([]PhaseDates, 0, len(tpl.Phases))
	for _, p := range tpl.Phases {
		if p.Duration <= 0 {
			return SprintPlan{}, fmt.Errorf("phase %s duration must be > 0", p.Key)
		}
		var anchor time.Time
		switch p.RelativeTo {
		case RelativeSprintStart:
			anchor = start
		case RelativeSprintEnd:
			anchor = end
		default:
			return SprintPlan{}, fmt.Errorf("phase %s unsupported relative_to %q", p.Key, p.RelativeTo)
		}
		phaseStart := AddWorkingDays(anchor, p.Offset)
		phaseEnd := AddWorkingDays(phaseStart, p.Duration-1)
		phases = append(phases, PhaseDates{
			Key:       p.Key,
			Name:      p.Name,
			Category:  p.Category,
			StartDate: phaseStart,
			EndDate:   phaseEnd,
		})
	}

	return SprintPlan{
		StartDate: start,
		EndDate:   end,
		Phases:    phases,
	}, nil
}

// DatesOverlap reports whether [aStart,aEnd] overlaps [bStart,bEnd] (inclusive).
func DatesOverlap(aStart, aEnd, bStart, bEnd time.Time) bool {
	a0, a1 := dateOnly(aStart), dateOnly(aEnd)
	b0, b1 := dateOnly(bStart), dateOnly(bEnd)
	return !a1.Before(b0) && !b1.Before(a0)
}
