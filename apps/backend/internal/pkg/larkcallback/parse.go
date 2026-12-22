package larkcallback

import (
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// Kind 可分享实体类型。详情页带对象 ID；列表入口见 shareRoute.ListLabel。
type Kind string

const (
	KindRequirement      Kind = "requirement"
	KindBug              Kind = "bug"
	KindFeedback         Kind = "feedback"
	KindMission          Kind = "mission"
	KindProject          Kind = "project"
	KindTopic            Kind = "topic"
	KindView             Kind = "view"
	KindResourceCalendar Kind = "resource_calendar"
	KindIteration        Kind = "iteration"
	KindSpace            Kind = "space"
	// KindDrawerPreview 旧宿主页 previewId，实体类型需查库推断。
	KindDrawerPreview Kind = "drawer_preview"
)

// Target 从分享 URL 解析出的对象。
type Target struct {
	Kind      Kind
	ID        string
	ListLabel string // 非空表示列表入口，标题用 FormatListTitle。
}

// shareRoute 一条可分享前端路由，只用于 path（详情前缀 / 列表入口）。
type shareRoute struct {
	Kind         Kind
	DetailPrefix string   // 非空：/prefix/:id 为详情
	ListPaths    []string // 精确列表 path
	ListLabel    string
}

// 分享契约。别名/旧 path 留在对应条目，直到确认无外部分享。
var shareRoutes = []shareRoute{
	{Kind: KindFeedback, DetailPrefix: "/project-space/feedbacks/", ListPaths: []string{"/project-space/feedbacks"}, ListLabel: "反馈列表"},
	{
		Kind:         KindRequirement,
		DetailPrefix: "/project-space/requirements/",
		ListPaths:    []string{"/project-space/requirements", "/project-space/requirements-v2", "/project-space/requirements-legacy"},
		ListLabel:    "需求列表",
	},
	{
		Kind:         KindRequirement,
		DetailPrefix: "/board/",
	},
	{
		Kind:         KindProject,
		DetailPrefix: "/project-space/projects/",
		ListPaths:    []string{"/project-space/projects"},
		ListLabel:    "项目列表",
	},
	{
		Kind:         KindBug,
		DetailPrefix: "/project-space/bugs/",
		ListPaths:    []string{"/project-space/bugs"},
		ListLabel:    "BUG列表",
	},
	{
		Kind:      KindMission,
		ListPaths: []string{"/project-space/tasks"},
		ListLabel: "任务列表",
	},
	{
		Kind:         KindView,
		DetailPrefix: "/project-space/view-management/",
		ListPaths:    []string{"/project-space/view-management"},
		ListLabel:    "视图列表",
	},
	{
		Kind:         KindResourceCalendar,
		DetailPrefix: "/project-space/resource-calendar/",
		ListPaths:    []string{"/project-space/resource-calendar"},
		ListLabel:    "资源日历列表",
	},
	{
		Kind:         KindTopic,
		DetailPrefix: "/topics/",
		ListPaths:    []string{"/topics"},
		ListLabel:    "话题列表",
	},
	{
		ListPaths: []string{"/project-space/sprints"},
		ListLabel: "迭代列表",
	},
	{
		ListPaths: []string{"/project-space/space-management"},
		ListLabel: "空间配置",
	},
}

var kindLabel = map[Kind]string{
	KindRequirement:      "需求",
	KindBug:              "BUG",
	KindFeedback:         "反馈",
	KindMission:          "任务",
	KindProject:          "项目",
	KindTopic:            "话题",
	KindView:             "视图",
	KindResourceCalendar: "资源日历",
	KindIteration:        "迭代",
	KindSpace:            "空间",
}

// queryKindByParam 对齐 QUERY-PARAM-STANDARD.md。顺序即优先级：嵌套打开对象优先。
// spaceId 是全站上下文，不作为打开对象；仅空间配置列表靠 path 兜底。
// viewId 仅当值为查询视图 UUID 时才是打开对象；requirements_system_* 等系统 Tab 忽略。
var queryKindByParam = []struct {
	keys []string
	kind Kind
}{
	{[]string{"independentTask"}, KindMission},
	{[]string{"bugId", "previewBugId"}, KindBug},
	{[]string{"requirementId", "previewRequirementId"}, KindRequirement},
	{[]string{"feedbackId"}, KindFeedback},
	{[]string{"projectId", "previewProjectId"}, KindProject},
	{[]string{"viewId"}, KindView},
	{[]string{"resourceCalendarId"}, KindResourceCalendar},
	{[]string{"iterationId"}, KindIteration},
	{[]string{"previewId"}, KindDrawerPreview},
}

// ParseShareURL 从飞书回调里的完整 URL 解析可预览对象。host 忽略。
// 顺序：标准 query（打开对象）→ 详情 path → 列表入口。
func ParseShareURL(raw string) (Target, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Target{}, false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Target{}, false
	}
	path := normalizeSharePath(u.Path)
	if path == "" {
		path = normalizeSharePath(raw)
	}
	if queryTarget, queryOK := parseShareQueryTarget(u); queryOK {
		return queryTarget, true
	}
	if pathTarget, pathOK := parsePathDetail(path); pathOK {
		return pathTarget, true
	}
	if label, ok := lookupListLabel(path); ok {
		return Target{ListLabel: label}, true
	}
	return Target{}, false
}

func parsePathDetail(path string) (Target, bool) {
	for _, route := range shareRoutes {
		if route.DetailPrefix == "" || !strings.HasPrefix(path, route.DetailPrefix) {
			continue
		}
		rest := strings.Trim(strings.TrimPrefix(path, route.DetailPrefix), "/")
		id, _, _ := strings.Cut(rest, "/")
		id, err := url.PathUnescape(id)
		if err != nil {
			return Target{}, false
		}
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 128 {
			return Target{}, false
		}
		return Target{Kind: route.Kind, ID: id}, true
	}
	return Target{}, false
}

func parseShareQueryTarget(u *url.URL) (Target, bool) {
	if u == nil {
		return Target{}, false
	}
	q := u.Query()
	for _, spec := range queryKindByParam {
		for _, key := range spec.keys {
			id := shareQueryID(q.Get(key))
			if id == "" {
				continue
			}
			if key == "viewId" && !isShareObjectID(id) {
				continue
			}
			return Target{Kind: spec.kind, ID: id}, true
		}
	}
	return Target{}, false
}

func isShareObjectID(raw string) bool {
	return uuid.Validate(raw) == nil
}

func lookupListLabel(path string) (string, bool) {
	for _, route := range shareRoutes {
		for _, p := range route.ListPaths {
			if path == p {
				return route.ListLabel, true
			}
		}
	}
	return "", false
}

func shareQueryID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 128 {
		return ""
	}
	return raw
}

func normalizeSharePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return "/"
	}
	return path
}

// FormatTitle 生成 inline 标题，对齐飞书「[类型] 对象名」解析样式。
func FormatTitle(kind Kind, title string) string {
	label := kindLabel[kind]
	if label == "" {
		label = "Codrive"
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return "[" + label + "]"
	}
	return "[" + label + "] " + title
}

// FormatListTitle 列表入口兜底标题，如「Codrive 项目列表」。
func FormatListTitle(listLabel string) string {
	listLabel = strings.TrimSpace(listLabel)
	if listLabel == "" {
		return "[Codrive]"
	}
	return "Codrive " + listLabel
}
