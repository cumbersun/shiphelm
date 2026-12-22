package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest"
	"gopkg.in/yaml.v3"
)

// 本文件把三处彼此独立的声明钉在一起：
//
//	1. Agent 写路由注册在 agentMCPUserAuthenticatedRoutes；
//	2. Agent 中间件链上挂了 requestEventMw（否则请求根本不进 request_events）；
//	3. event-consumer 的 topology YAML 里声明了这条路由（否则事件无从推导）。
//
// REQ-3560 就是三缺一：路由注册了、YAML 也写了，唯独中间件没挂，YAML 成了死代码，
// 没有任何测试会发现。三者任缺其一，Agent 写入的对象都会静悄悄地进不了 Nexus——
// 不报错、不告警，很久以后表现为"检索不到"，且极难归因。
//
// 新增一条会改动 Nexus 同步资源的 Agent 写路由却不补 topology 时，这里必须失败。

// topologyResourceDir 是 event-consumer 的资源声明目录。两个 app 是各自独立的 Go
// module，backend 不能 import 它的 topology 包，因此这里按文件读 YAML，并在下面
// 自带一份最小的路径归一化实现（与 topology.matchPathSegment 的段内通配规则同源）。
const topologyResourceDir = "../../../event-consumer/etc/resources"

// agentTopologyExemptions 列出**不需要**topology 声明的 Agent 非 GET 路由。
// 每一条都要写清理由；想加新条目，先问自己"这条路由到底改没改 Nexus 同步的资源"。
var agentTopologyExemptions = map[string]string{
	"POST /api/agent/bugs/:ownerId/documents/:childId/remove":           "原生 Bug 文档删除不产生 Nexus 资源事件",
	"POST /api/agent/requirements/:ownerId/attachments/:childId/remove": "原生 AttachmentLogic.Delete 只移除附件绑定",
	"POST /api/agent/projects/:ownerId/attachments/:childId/remove":     "原生 AttachmentLogic.Delete 只移除附件绑定",
	"POST /api/agent/bugs/:ownerId/attachments/:childId/remove":         "原生 AttachmentLogic.Delete 只移除附件绑定",
	// 用例集不是 Nexus 同步资源：上下文同步是批次三（C3）启用的独立链路
	// （casesync Adapter + case_context_sync_states），不走 event-consumer topology。
	// 批次三接入时把本条移除并在 resources YAML 登记。
	"POST /api/agent/case-docs":                                  "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-reviews":                               "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-reviews/:id/marks":                     "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-reviews/:id/close":                     "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-reviews/:id/participants/:userId/done": "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-reviews/:id/comments":                  "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-sets/:id/publish":                      "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-sets/:id/move":                         "复用事务内集合移动与请求回执",
	"POST /api/agent/requirements/:id/type-switch":               "原生类型切换在事务提交后发布 requirement.type_changed",
	"POST /api/agent/case-sets/:id/delete":                       "复用事务内集合删除与请求回执",
	"POST /api/agent/case-sets/:id/archive":                      "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-sets/:id/unarchive":                    "复用原生用例域处理及其独立同步路径",
	"POST /api/agent/case-sets/save":                             "用例域写入：Nexus 同步待批次三（C3）接入，当前不产生下游事件",
	// REQ-6943：只读、原生独立事件链与显式直传逐项登记，不能按整个前缀放行。
	"POST /api/agent/missions:search":                                   "只读：MIS查询/数据库统计",
	"POST /api/agent/workload:query":                                    "只读：WI/MIS统一数据库统计",
	"POST /api/agent/feedbacks:search":                                  "只读：正式反馈查询",
	"POST /api/agent/releases:query":                                    "只读：发布看板查询",
	"POST /api/agent/iteration-calendars:preview":                       "只读：正式迭代模板预览",
	"POST /api/agent/missions/:ownerId/artifact-uploads:prepare":        "只建DRAFT存储占位/预签名，不生成业务文档；同旧WI prepare",
	"POST /api/agent/bugs/:ownerId/artifact-uploads:prepare":            "只建DRAFT存储占位/预签名，不生成业务文档；同旧WI prepare",
	"POST /api/agent/projects/:ownerId/artifact-uploads:prepare":        "只建DRAFT存储占位/预签名，不生成业务文档；同旧WI prepare",
	"POST /api/agent/iterations":                                        "原生迭代/日历服务，不属于既有Nexus资源拓扑；人工iteration路由同样无此同步链",
	"PATCH /api/agent/iterations/:id":                                   "原生迭代/日历服务，不属于既有Nexus资源拓扑；人工iteration路由同样无此同步链",
	"PATCH /api/agent/iteration-calendars/:id":                          "原生迭代/日历服务，不属于既有Nexus资源拓扑；人工iteration路由同样无此同步链",
	"POST /api/agent/iteration-calendars:batch":                         "原生迭代/日历服务，不属于既有Nexus资源拓扑；人工iteration路由同样无此同步链",
	"POST /api/agent/feedbacks":                                         "反馈mutation原生事务写activity_outbox及通知；不是Nexus资源。派生Bug/需求另有正式拓扑，不能一并豁免",
	"PATCH /api/agent/feedbacks/:id/draft":                              "反馈mutation原生事务写activity_outbox及通知；不是Nexus资源。派生Bug/需求另有正式拓扑，不能一并豁免",
	"POST /api/agent/feedbacks/:id/actions":                             "反馈mutation原生事务写activity_outbox及通知；不是Nexus资源。派生Bug/需求另有正式拓扑，不能一并豁免",
	"POST /api/agent/feedbacks/:id/delete":                              "反馈mutation原生事务写activity_outbox及通知；不是Nexus资源。派生Bug/需求另有正式拓扑，不能一并豁免",
	"POST /api/agent/feedbacks/:id/links":                               "反馈mutation原生事务写activity_outbox及通知；不是Nexus资源。派生Bug/需求另有正式拓扑，不能一并豁免",
	"DELETE /api/agent/feedbacks/:id/links/:linkId":                     "反馈mutation原生事务写activity_outbox及通知；不是Nexus资源。派生Bug/需求另有正式拓扑，不能一并豁免",
	"POST /api/agent/bugs/:ownerId/artifact-uploads/:uploadId:complete": "Bug 文档无 Nexus 同步。描述附件复用 AttachmentLogic.Create 的提交后 Nexus 导入。",
	"POST /api/agent/bugs/:ownerId/documents/links":                     "原生bug_documents，不伪装task_artifacts；与人工bug_document_logic相同无Nexus同步；本需求不提供知识材料导入",
	"POST /api/agent/topic/rooms/:roomId/topics":                        "Mongo议题/文档/人工讨论，原生SSE与文档contextSearch派生；不是PG activity_topic或Nexus资源，不启动代理",
	"PATCH /api/agent/topic/topics/:topicId":                            "Mongo议题/文档/人工讨论，原生SSE与文档contextSearch派生；不是PG activity_topic或Nexus资源，不启动代理",
	"POST /api/agent/topic/topics/:topicId/documents":                   "Mongo议题/文档/人工讨论，原生SSE与文档contextSearch派生；不是PG activity_topic或Nexus资源，不启动代理",
	"PATCH /api/agent/topic/documents/:id":                              "Mongo议题/文档/人工讨论，原生SSE与文档contextSearch派生；不是PG activity_topic或Nexus资源，不启动代理",
	"POST /api/agent/topic/topics/:topicId/discussions":                 "Mongo议题/文档/人工讨论，原生SSE与文档contextSearch派生；不是PG activity_topic或Nexus资源，不启动代理",

	// —— 只读检索：方法是 POST 只因为要带复杂查询体，不改任何状态。 ——
	"POST /api/agent/entities:resolve":               "只读：实体解析",
	"POST /api/agent/users:search":                   "只读：用户检索",
	"POST /api/agent/requirement-nodes:search":       "只读：节点检索",
	"POST /api/agent/work-items:search":              "只读：工作项检索",
	"POST /api/agent/audit-logs:search":              "只读：审计检索",
	"POST /api/agent/enums:search":                   "只读：枚举检索",
	"POST /api/agent/iterations:search":              "只读：迭代检索",
	"POST /api/agent/requirement-artifacts:search":   "只读：产物检索",
	"POST /api/agent/lark-document-blocks:search":    "只读：飞书文档块",
	"POST /api/agent/lark-spreadsheet-sheets:search": "只读：飞书电子表格工作表",
	"POST /api/agent/lark-spreadsheet-values:search": "只读：飞书电子表格单元格范围",
	"POST /api/agent/lark-bitable-records:search":    "只读：飞书多维表格记录",
	"POST /api/agent/lark-wiki-nodes:get":            "只读：飞书知识库节点",
	"POST /api/agent/bugs:search":                    "只读：Bug 检索",
	"POST /api/agent/bugs/remind-candidates:search":  "只读：催办候选检索",
	"POST /api/agent/projects:search":                "只读：项目检索",
	"POST /api/agent/templates:search":               "只读：模板检索",
	"POST /api/agent/spaces:search":                  "只读：空间检索",
	"POST /api/agent/businesses:search":              "只读：业务线检索",
	"POST /api/agent/requirements:search":            "只读：需求检索",
	"POST /api/agent/comments:search":                "只读：评论检索",
	"POST /api/agent/activity:list":                  "只读：动态列表",
	"POST /api/agent/workbench/board:query":          "只读：我的工作看板（POST 只因为要带查询体）",
	"POST /api/agent/query-views:search":             "只读：保存视图列表",
	"POST /api/agent/query-views/:id:run":            "只读：按视图定义拉当前结果",
	"POST /api/agent/tasks:search":                   "只读：任务执行记录",
	"POST /api/agent/schedules:query":                "只读：排期查询",

	// —— 写，但改的不是 Nexus 同步资源 ——
	// 协作群绑定存在 Codrive 自己的 lark_chat_bindings 表里，改它不动需求/项目的任何
	// 同步字段：人工侧那条 POST /api/lark-chats 同样不在拓扑里，lark_chat_logic.go
	// 里也没有任何 outbox 写入（已 grep 确认）。外部副作用发生在飞书那侧，不在 Nexus。
	"POST /api/agent/lark-chats": "写但非 Nexus 资源：协作群绑定在 lark_chat_bindings，人工侧同样不发事件",

	// —— 写，但不产生领域事件。 ——
	"POST /api/agent/work-items/:workItemId/artifact-uploads:prepare": "只建 DRAFT 占位、不产生用户可见对象；且响应体是预签名 URL，已在忽略名单里显式排除",
	// 图片落图床 + 一行 storage_objects，不碰任何业务对象：这一步只是把字节换成一个 URL。
	// 真正进 Nexus 的是随后那次 bug.save / requirement.save——URL 作为 <img> 写进描述正文，
	// 由那条路由的事件带走。在这里再发一次事件等于把同一张图记两遍。
	"POST /api/agent/images:upload":   "写但不产生领域事件：只落存储换 URL，内容由随后的 bug/requirement 写入携带",
	"POST /api/agent/bugs/:id/remind": "只发催办通知，不改 Bug 自身状态",

	// —— 归属另一条事件链。 ——
	"POST /api/agent/activity/items": "动态/评论事件由动态区（moments）自己的链路产生，不走本仓 resource topology；人工路径 /api/activity/comments 同样不在这些 YAML 里",
	"POST /api/agent/comments":       "同上：评论走动态区链路",
}

func TestAgentWriteRoutesAreDeclaredInEventTopology(t *testing.T) {
	declared, err := loadTopologyRoutePatterns(topologyResourceDir)
	if err != nil {
		t.Fatalf("加载 topology 资源目录失败：%v", err)
	}
	if len(declared) == 0 {
		t.Fatalf("topology 资源目录 %s 里一条路由都没读到，多半是路径写错了", topologyResourceDir)
	}

	var missing []string
	live := map[string]struct{}{}
	for _, route := range agentMCPUserAuthenticatedRoutes(nil) {
		if route.Method == http.MethodGet {
			continue
		}
		key := route.Method + " " + route.Path
		live[key] = struct{}{}
		if _, exempt := agentTopologyExemptions[key]; exempt {
			continue
		}
		if _, ok := declared[normalizeRouteKey(route.Method, route.Path)]; !ok {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("下列 Agent 写路由没有在 event-consumer 的 topology YAML 里声明，"+
			"它们的写入不会产生任何下游事件、进不了 Nexus：\n  %s\n"+
			"补法二选一：在 %s 对应资源的 routes 里加一条 pattern；"+
			"或者确认它确实不改 Nexus 同步资源，写进 agentTopologyExemptions 并说明理由。",
			strings.Join(missing, "\n  "), topologyResourceDir)
	}

	// 豁免名单不能烂掉：路由改了名或下线了，对应豁免必须一起清理，
	// 否则它会在下一条同名路由上变成一张免死金牌。
	var stale []string
	for key := range agentTopologyExemptions {
		if _, ok := live[key]; !ok {
			stale = append(stale, key)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("下列豁免项已经没有对应的 Agent 路由了，请从 agentTopologyExemptions 删除：\n  %s",
			strings.Join(stale, "\n  "))
	}
}

// TestAgentRouteChainCapturesRequestEvents 钉住中间件这一环。
// 路由注册了、YAML 也写了，只要这一层缺席，整条事件链依然是死的。
func TestAgentRouteChainCapturesRequestEvents(t *testing.T) {
	var executed []string
	probe := func(name string) rest.Middleware {
		return func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				executed = append(executed, name)
				next(w, r)
			}
		}
	}

	_, agentCombinedMw := composeOuterRouteMiddlewares(
		probe("auth"),
		probe("agentUserAuth"),
		probe("perm"),
		probe("agentPerm"),
		probe("audit"),
		probe("agentService"),
		probe("agentCredentialScope"),
		probe("requestEvent"),
	)

	handlerReached := false
	// 链头是真的 activityOperationMiddleware，它会读请求，所以要给真的 request/recorder。
	request := httptest.NewRequest(http.MethodPost, "/api/agent/bugs", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	agentCombinedMw(func(http.ResponseWriter, *http.Request) { handlerReached = true })(httptest.NewRecorder(), request)

	if !handlerReached {
		t.Fatalf("Agent 中间件链没有走到 handler，探针链路本身就不成立：%v", executed)
	}
	if !middlewareExecuted(executed, "requestEvent") {
		t.Fatalf("Agent 中间件链上没有 requestEventMw，Agent 写入不会进 request_events，"+
			"下游事件全线为空。实际执行到的中间件：%v", executed)
	}
	if middlewareExecuted(executed, "audit") {
		t.Fatalf("Agent 链不应挂通用异步审计中间件（Agent 写入已在业务事务内同步写动作审计），"+
			"实际执行到的中间件：%v", executed)
	}
}

func middlewareExecuted(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// loadTopologyRoutePatterns 读出资源目录里声明的全部路由，键为归一化后的 "METHOD /path"。
func loadTopologyRoutePatterns(dir string) (map[string]struct{}, error) {
	entries, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	type resourceDoc struct {
		Routes []struct {
			Pattern string `yaml:"pattern"`
		} `yaml:"routes"`
	}
	patterns := make(map[string]struct{})
	for _, entry := range entries {
		raw, err := os.ReadFile(entry)
		if err != nil {
			return nil, err
		}
		// 顺带把 YAML 语法也验了：这些文件目前没有任何测试会加载它们。
		var doc map[string]resourceDoc
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, resource := range doc {
			for _, route := range resource.Routes {
				method, path, ok := strings.Cut(strings.TrimSpace(route.Pattern), " ")
				if !ok {
					continue
				}
				patterns[normalizeRouteKey(method, path)] = struct{}{}
			}
		}
	}
	return patterns, nil
}

// normalizeRouteKey 把 go-zero 的 ":param" 与 topology 的 "{param}" 归一到同一形状，
// 只保留"这一段是变量"这个事实，参数叫什么名字不参与比对。
//
// 两侧都存在"变量 + :动作"的段（go-zero 写作 ":uploadId:complete"，
// topology 写作 "{uploadId}:complete"），归一后都是 "{*}:complete"——
// 动作后缀是路由语义的一部分，必须保留，不能一起吃掉。
func normalizeRouteKey(method, path string) string {
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		switch {
		case strings.HasPrefix(segment, ":"):
			// ":uploadId:complete" → 参数名到第二个冒号为止，其后是字面后缀。
			_, suffix, found := strings.Cut(segment[1:], ":")
			if found {
				segments[i] = "{*}:" + suffix
			} else {
				segments[i] = "{*}"
			}
		case strings.Contains(segment, "{"):
			prefix, rest, _ := strings.Cut(segment, "{")
			_, suffix, _ := strings.Cut(rest, "}")
			segments[i] = prefix + "{*}" + suffix
		}
	}
	return strings.ToUpper(method) + " " + strings.Join(segments, "/")
}
