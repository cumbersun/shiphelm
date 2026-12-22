package logic

import (
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

// 把一行 audit 记录解析成「可展示、可点击」的对象（REQ-5209 / 2.4）。
//
// 原来的做法是在 SQL 里 coalesce 四个编号字段（requirement_no / bug_no /
// work_item_no / project_key）并直接取 result->>'url'。2026-09-25 连 test 库复盘
// 发现两个硬伤：
//
//  1. **多数类型的 result 里根本没有 url**。近 60 天成功写入统计：
//     BUG 709 条里有 url 的 0 条、WORK_ITEM 231 条里 0 条、PROJECT 29 条里 0 条，
//     REQUIREMENT 也只有 221/827。于是除需求外的对象**永远只能显示名字、点不开**
//     ——AC-5.1 当初只拿需求验过，所以没暴露。
//  2. **漏了 6 种对象**。实际出现过 10 种 resource_type，SQL 只覆盖 4 种；
//     漏掉的里面 BUG_BATCH(105) 与 REQUIREMENT_BATCH(51) 量还不小，
//     而批量建单恰恰是一次产出十几条、最需要链接回去的场景。
//
// 所以改成：**工具给了 url 就用工具的**（它带 spaceId，最准，前端改路由也不会漂），
// 没给才按 resource_type 兜底拼。兜底路由与 apps/frontend/src/App.tsx 的 path
// 定义、comment_logic.go 既有的拼法保持一致；不带 spaceId 也能打开。
const (
	routeRequirement = "/project-space/requirements/%s"
	routeBug         = "/project-space/bugs/%s"
	routeProject     = "/project-space/projects/%s"
	// 工作项没有独立详情页，挂在需求下（App.tsx: requirements/:id/work-items/:workItemId）。
	routeWorkItem = "/project-space/requirements/%s/work-items/%s"
)

// turnWriteResult 是 audit_logs.context->'result' 里我们会用到的字段全集。
// 各对象类型共用一个结构体：字段缺失时是零值，按 resource_type 分支各取所需。
type turnWriteResult struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Name  string `json:"name"`

	RequirementNo string `json:"requirement_no"`
	BugNo         string `json:"bug_no"`
	WorkItemNo    string `json:"work_item_no"`
	No            string `json:"no"`
	ProjectKey    string `json:"project_key"`

	ID            string `json:"id"`
	RequirementID string `json:"requirement_id"`
	WorkItemID    string `json:"work_item_id"`

	// ARTIFACT
	FileName string `json:"file_name"`

	// ACTIVITY / TASK：评论、话题这类不落独立页面的对象，链接指向它的宿主。
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
	ItemType   string `json:"item_type"`

	// NODE
	CurrentPhaseCode string `json:"current_phase_code"`

	// 批量建单：一次产出多个对象，全在 created 里。
	Created []struct {
		ID            string `json:"id"`
		Title         string `json:"title"`
		RequirementNo string `json:"requirement_no"`
		BugNo         string `json:"bug_no"`
	} `json:"created"`
	Total int `json:"total"`
}

// turnWritesFromAudit 把一行 audit 展开成 0..N 个可展示对象。
// 返回多个只发生在批量建单上——一次调用真的建了 N 条，就该列 N 条。
func turnWritesFromAudit(resourceType, resourceID string, rawResult []byte) []larkabee.TurnWrite {
	resourceType = strings.ToUpper(strings.TrimSpace(resourceType))
	var r turnWriteResult
	if len(rawResult) > 0 {
		// 解析失败不致命：退化成"只有类型和 id"，至少让人知道动过什么。
		_ = json.Unmarshal(rawResult, &r)
	}

	switch resourceType {
	case "REQUIREMENT_BATCH", "BUG_BATCH":
		return batchTurnWrites(resourceType, r)
	case "REQUIREMENT":
		return single(resourceType, firstNonEmpty(r.RequirementNo), r.Title,
			pickURL(r.URL, routeRequirement, firstNonEmpty(r.ID, resourceID)))
	case "BUG":
		return single(resourceType, firstNonEmpty(r.BugNo), r.Title,
			pickURL(r.URL, routeBug, firstNonEmpty(r.ID, resourceID)))
	case "PROJECT":
		// 项目的 result 里既没有 title 也没有 url（test 库 29/29），只有 project_key。
		return single(resourceType, firstNonEmpty(r.ProjectKey), firstNonEmpty(r.Name, r.Title),
			pickURL(r.URL, routeProject, firstNonEmpty(r.ID, resourceID)))
	case "WORK_ITEM":
		id := firstNonEmpty(r.WorkItemID, r.ID, resourceID)
		url := strings.TrimSpace(r.URL)
		if url == "" && r.RequirementID != "" && id != "" {
			url = fmt.Sprintf(routeWorkItem, r.RequirementID, id)
		}
		return single(resourceType, firstNonEmpty(r.WorkItemNo, r.No), r.Title, url)
	case "NODE":
		// 节点没有自己的页面，链接指向它所属的需求。
		return single(resourceType, "", firstNonEmpty(r.Title, r.CurrentPhaseCode),
			pickURL(r.URL, routeRequirement, r.RequirementID))
	case "ARTIFACT":
		// 产物挂在工作项下，但 result 里只有 work_item_id、没有 requirement_id，
		// 拼不出完整的工作项路由。宁可只给文件名不给链接，也不拼一个打不开的。
		return single(resourceType, "", firstNonEmpty(r.FileName, r.Title), strings.TrimSpace(r.URL))
	case "ACTIVITY", "TASK":
		return single(resourceType, "", activityLabel(r), activityHostURL(r))
	default:
		return single(resourceType, "", r.Title, strings.TrimSpace(r.URL))
	}
}

func batchTurnWrites(resourceType string, r turnWriteResult) []larkabee.TurnWrite {
	route := routeRequirement
	childType := "REQUIREMENT"
	if resourceType == "BUG_BATCH" {
		route, childType = routeBug, "BUG"
	}
	writes := make([]larkabee.TurnWrite, 0, len(r.Created))
	for _, c := range r.Created {
		number := firstNonEmpty(c.RequirementNo, c.BugNo)
		if number == "" && c.Title == "" && c.ID == "" {
			continue
		}
		url := ""
		if c.ID != "" {
			url = fmt.Sprintf(route, c.ID)
		}
		writes = append(writes, larkabee.TurnWrite{
			ObjectType: childType, ObjectID: c.ID, Number: number, Title: c.Title, URL: url,
		})
	}
	return writes
}

// activityLabel：评论/话题没有标题，用正文没有意义（可能很长），用类型说明。
func activityLabel(r turnWriteResult) string {
	if t := strings.TrimSpace(r.Title); t != "" {
		return t
	}
	switch strings.ToLower(strings.TrimSpace(r.ItemType)) {
	case "comment":
		return "评论"
	case "reply":
		return "回复"
	case "topic":
		return "话题"
	}
	return "动态"
}

// activityHostURL：动态不落独立页面，链接指向宿主对象。
func activityHostURL(r turnWriteResult) string {
	if u := strings.TrimSpace(r.URL); u != "" {
		return u
	}
	id := strings.TrimSpace(r.ObjectID)
	if id == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(r.ObjectType)) {
	case "requirement":
		return fmt.Sprintf(routeRequirement, id)
	case "bug":
		return fmt.Sprintf(routeBug, id)
	case "project":
		return fmt.Sprintf(routeProject, id)
	}
	// task 等宿主没有独立页面，不猜。
	return ""
}

func single(objectType, number, title, url string) []larkabee.TurnWrite {
	number, title, url = strings.TrimSpace(number), strings.TrimSpace(title), strings.TrimSpace(url)
	if number == "" && title == "" && url == "" {
		return nil
	}
	return []larkabee.TurnWrite{{ObjectType: objectType, Number: number, Title: title, URL: url}}
}

// pickURL 优先用工具返回的 url（带 spaceId，最准），否则按模板兜底拼。
func pickURL(toolURL, route, id string) string {
	if u := strings.TrimSpace(toolURL); u != "" {
		return u
	}
	if id = strings.TrimSpace(id); id != "" {
		return fmt.Sprintf(route, id)
	}
	return ""
}

// firstNonEmpty 复用 lifecycle_api_logic.go 里已有的那个（返回未 trim 的原值，
// 下游 single() 与 renderTurnWriteLinks 都会再 trim，行为等价）。
