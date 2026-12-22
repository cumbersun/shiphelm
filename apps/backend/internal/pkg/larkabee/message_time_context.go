package larkabee

import "time"

// Abee daily/TODO business dates already use UTC+8. Make that existing contract
// visible to interactive turns instead of inheriting the model server's date.
var larkBusinessTimeZone = time.FixedZone("UTC+08:00", 8*3600)

func larkMessageTimeContext(at time.Time, source string) map[string]string {
	local := at.In(larkBusinessTimeZone)
	return map[string]string{
		"reference_time": local.Format(time.RFC3339),
		"timezone":       larkBusinessTimeZone.String(),
		"anchor_source":  source,
		"today":          local.Format(time.DateOnly),
		"yesterday":      local.AddDate(0, 0, -1).Format(time.DateOnly),
		"tomorrow":       local.AddDate(0, 0, 1).Format(time.DateOnly),
		"note":           "今天、昨天、明天等相对日期以本轮reference_time在业务时区的日期为锚点，跨午夜排队仍按原提问时刻理解，不沿用历史对话日期或模型服务器日期；用户给出绝对日期或明确其他时区时按其指定范围。引用消息的时间只说明被引用内容，不替换本轮时间锚点。",
	}
}
