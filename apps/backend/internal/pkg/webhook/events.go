package webhook

import "strings"

// SupportedEventTypes is the complete Codrive webhook event catalog.
// Keep this list as the single source of truth for subscription validation and
// provider preset defaults.
var supportedEventTypes = []string{
	"space.created",
	"space.updated",
	"space.deleted",
	"business.created",
	"business.updated",
	"business.deleted",
	"project.created",
	"project.updated",
	"project.members_changed",
	"project.deleted",
	"requirement.created",
	"requirement.updated",
	"requirement.status_changed",
	"requirement.type_changed",
	"requirement.relation_changed",
	"requirement.comment_changed",
	"requirement.material_link_changed",
	"requirement.deleted",
	"bug.created",
	"bug.updated",
	"bug.status_changed",
	"bug.comment_changed",
	"bug.deleted",
	"node.created",
	"node.updated",
	"node.status_changed",
	"node.deleted",
	"task.created",
	"task.status_changed",
	"task.completed",
	"work_item.created",
	"work_item.updated",
	"work_item.status_changed",
	"work_item.deleted",
	"artifact.created",
	"artifact.updated",
	"artifact.deleted",
}

// SupportedEventTypes returns a copy so callers cannot mutate the shared
// catalog and silently change validation/default behavior at runtime.
func SupportedEventTypes() []string {
	return append([]string(nil), supportedEventTypes...)
}

// TestPingEventType 「发一条测试」用的事件类型。
//
// 刻意不放进 supportedEventTypes：它不可被订阅，只在用户点「发一条测试」时出现。
// 这样接收端一眼就能分辨"这是人点出来的测试"还是真实业务事件——
// 拿一个真事件名（比如 requirement.updated）冒充测试，会让接收端的处理逻辑真的跑一遍。
const TestPingEventType = "test.ping"

// IsSupportedEventType 事件名是否在目录里。
// 校验与展开用途都走它，免得各处各写一份 map 查找。
func IsSupportedEventType(eventType string) bool {
	eventType = strings.TrimSpace(eventType)
	for _, supported := range supportedEventTypes {
		if supported == eventType {
			return true
		}
	}
	return false
}
