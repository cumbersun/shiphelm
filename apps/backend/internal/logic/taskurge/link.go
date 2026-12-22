package taskurge

import (
	"net/url"
	"strings"
	"time"
)

const shanghaiOffset = 8 * 60 * 60

// TaskPageURL 拼催办跳转地址，与工作台 taskRemindPath 一致。
// open 进入任务详情；complete 回到需求详情并带 workItemId、intent=complete，由该页弹出确认完成。
func TaskPageURL(base, requirementID, spaceID, workItemID, cardID, urgeID, intent string) string {
	requirementID = strings.TrimSpace(requirementID)
	workItemID = strings.TrimSpace(workItemID)
	if requirementID == "" || workItemID == "" {
		return ""
	}
	if intent != "open" && intent != "complete" {
		return ""
	}
	values := url.Values{}
	if spaceID = strings.TrimSpace(spaceID); spaceID != "" {
		values.Set("spaceId", spaceID)
	}
	if cardID = strings.TrimSpace(cardID); cardID != "" {
		values.Set("cardId", cardID)
	}
	if urgeID = strings.TrimSpace(urgeID); urgeID != "" {
		values.Set("urge", urgeID)
	}
	path := "/project-space/requirements/" + url.PathEscape(requirementID)
	if intent == "open" {
		path += "/work-items/" + url.PathEscape(workItemID)
	} else {
		values.Set("workItemId", workItemID)
		values.Set("intent", intent)
	}
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return path
	}
	return base + path
}

func overdueDays(due, now time.Time) int {
	loc := time.FixedZone("Asia/Shanghai", shanghaiOffset)
	dueDay := dateOnly(due.In(loc))
	today := dateOnly(now.In(loc))
	days := int(today.Sub(dueDay).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

func dateOnly(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, value.Location())
}
