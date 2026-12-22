package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gopkg.in/yaml.v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Agent 的只读检索接口用 POST 只是因为查询条件塞不进网址，本身什么都不改，
// 推导不出任何下游事件；记进 request_events 纯属占地方，还会把返回内容整包多存一份。
// 忽略名单用段内通配（/api/agent/*:search 这类）一次盖住整片。
//
// 通配的代价是"盖得可能比想盖的多"：哪天有人加一条名字以 :search 结尾却真的会写数据
// 的路由，它会被静悄悄地挡在 request_events 之外，下游事件从此缺一块，且不报错。
// 本测试就是防这个——真正拿本仓配置里的规则去跑每一条 Agent 路由，
// 被挡住的必须是下面这份"确认过不产生事件"的清单里的，一条不多一条不少。
//
// 守的是 aicp-local.yaml 这一份。线上三个环境的名单在 Nacos，本仓测不到，
// 加规则时两边都要改：2026-09-10 就实测到过两边不一致——
// /api/workbench/work-items/query 只加进了 Nacos，本地这份没有，
// 于是开发机本地跑的 backend 把它一路写进了 test 库（request_events.env='local'），
// 看上去像"线上忽略名单失效"，其实部署侧一直是好的。
var agentRoutesExpectedToSkipRequestEvent = map[string]string{
	"POST /api/agent/missions:search":                "只读：MIS查询/统计",
	"POST /api/agent/feedbacks:search":               "只读：反馈查询",
	"POST /api/agent/releases:query":                 "只读：发布看板查询",
	"POST /api/agent/workload:query":                 "只读：WI/MIS聚合统计",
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
	"POST /api/agent/query-views:search":             "只读：保存视图列表",
	"POST /api/agent/query-views/:id:run":            "只读：按视图定义拉当前结果",
	"POST /api/agent/tasks:search":                   "只读：任务执行记录",
	"POST /api/agent/schedules:query":                "只读：排期查询",
	"POST /api/agent/workbench/board:query":          "只读：我的工作看板",

	"POST /api/agent/work-items/:workItemId/artifact-uploads:prepare": "只建 DRAFT 占位，且响应体是预签名 URL，绝不能留库",
}

func TestRequestEventIgnoreListSkipsExactlyTheAgentReadRoutes(t *testing.T) {
	ignoreList := loadLocalRequestEventIgnoreList(t)
	if len(ignoreList) == 0 {
		t.Fatal("aicp-local.yaml 里没读到忽略名单，多半是路径或结构变了")
	}

	skipped := map[string]struct{}{}
	for _, route := range agentMCPUserAuthenticatedRoutes(nil) {
		if route.Method == http.MethodGet {
			continue
		}
		if !requestEventRecorded(t, ignoreList, route.Method, sampleConcretePath(route.Path)) {
			skipped[route.Method+" "+route.Path] = struct{}{}
		}
	}

	var unexpected, missing []string
	for key := range skipped {
		if _, ok := agentRoutesExpectedToSkipRequestEvent[key]; !ok {
			unexpected = append(unexpected, key)
		}
	}
	for key := range agentRoutesExpectedToSkipRequestEvent {
		if _, ok := skipped[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(unexpected) > 0 {
		sort.Strings(unexpected)
		t.Fatalf("下列 Agent 路由被忽略名单挡在了 request_events 之外，但它们不在"+
			"「确认过不产生事件」的清单里。如果它们真的会写数据，下游事件会从此缺一块且不报错：\n  %s",
			strings.Join(unexpected, "\n  "))
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("下列路由本该被忽略名单挡住，实际没挡住——多半是 aicp-local.yaml 里的规则漏了或写错了：\n  %s",
			strings.Join(missing, "\n  "))
	}
}

// requestEventRecorded 拿真实中间件跑一次请求，看它到底有没有往 request_events 落库。
// 这里刻意不去直接调那个包内的匹配函数：会不会记录才是要守的行为，
// 规则怎么匹配是它的内部实现。
func requestEventRecorded(t *testing.T, ignoreList []config.AuthAPI, method, path string) bool {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	enabled := true
	svcCtx := &svc.ServiceContext{
		Config: config.Config{RequestEvent: config.RequestEventConf{
			Enabled:    &enabled,
			IgnoreList: ignoreList,
		}},
		DefaultDB: gormDB,
	}
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO request_events")).
		WillReturnResult(sqlmock.NewResult(1, 1))

	request := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	middleware.NewRequestEventMiddleware(svcCtx)(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})(httptest.NewRecorder(), request)

	return mock.ExpectationsWereMet() == nil
}

func loadLocalRequestEventIgnoreList(t *testing.T) []config.AuthAPI {
	t.Helper()
	raw, err := os.ReadFile("../../etc/aicp-local.yaml")
	if err != nil {
		t.Fatalf("读 aicp-local.yaml 失败：%v", err)
	}
	var doc struct {
		RequestEvent struct {
			IgnoreList []config.AuthAPI `yaml:"IgnoreList"`
		} `yaml:"RequestEvent"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析 aicp-local.yaml 失败：%v", err)
	}
	return doc.RequestEvent.IgnoreList
}

// sampleConcretePath 把 go-zero 的路由模板填成一条真实路径。
// ":nodeId:complete" 这种"参数 + :动作"的段只替换参数部分，动作后缀要留着。
func sampleConcretePath(routePath string) string {
	segments := strings.Split(routePath, "/")
	for i, segment := range segments {
		if !strings.HasPrefix(segment, ":") {
			continue
		}
		_, suffix, found := strings.Cut(segment[1:], ":")
		if found {
			segments[i] = "2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb:" + suffix
		} else {
			segments[i] = "2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb"
		}
	}
	return strings.Join(segments, "/")
}
