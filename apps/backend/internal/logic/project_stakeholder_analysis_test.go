package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/glebarez/sqlite"
	"go.mongodb.org/mongo-driver/bson"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestProjectStakeholderAnalysisReadsWikiAsDocumentApp(t *testing.T) {
	const projectID = "63d6b26e-7c91-47ca-a8aa-9242d79538ad"
	const documentApp = "document-app"
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT DISTINCT .*lead_business_id.* FROM requirements AS r`).
		WillReturnRows(sqlmock.NewRows([]string{"lead_business_id"}))
	mock.ExpectQuery(`SELECT .* FROM "project_collaboration_businesses"`).
		WithArgs(projectID).
		WillReturnRows(sqlmock.NewRows([]string{"business_id", "business_name_snapshot", "roles"}))
	mock.ExpectQuery(`SELECT DISTINCT b.id, b.name FROM business AS b`).
		WithArgs("ACTIVE").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))

	mock.ExpectQuery(`SELECT id, name, parent_id FROM "business"`).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id"}))
	mock.ExpectQuery(`SELECT sb.business_id, sb.space_id, s.name AS space_name`).WillReturnRows(sqlmock.NewRows([]string{"business_id", "space_id", "space_name"}))
	lark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			var credentials struct {
				AppID string `json:"app_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&credentials); err != nil {
				t.Errorf("decode Lark token request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if credentials.AppID != documentApp {
				t.Errorf("Lark token requested for %q, want %q", credentials.AppID, documentApp)
				fmt.Fprint(w, `{"code":99991672}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"document-tenant-token","expire":7200}`)
		case "/open-apis/wiki/v2/spaces/get_node":
			if r.URL.Query().Get("token") != "wiki-token" || r.Header.Get("Authorization") != "Bearer document-tenant-token" {
				t.Error("Wiki lookup must use the document app token and the linked Wiki node")
			}
			fmt.Fprint(w, `{"code":0,"data":{"node":{"obj_type":"docx","obj_token":"doc-token"}}}`)
		case "/open-apis/docs/v1/content":
			w.WriteHeader(http.StatusForbidden) // legacy app with only raw content access
		case "/open-apis/docx/v1/documents/doc-token/raw_content":
			if r.Header.Get("Authorization") != "Bearer document-tenant-token" {
				t.Error("document read must use the document app token")
			}
			fmt.Fprint(w, `{"code":0,"data":{"content":"Project document text"}}`)
		default:
			t.Errorf("unexpected Lark request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer lark.Close()
	client := func(appID string) *larkopenapi.Client {
		return larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: lark.URL, AppID: appID, AppSecret: "test-secret"})
	}
	logic := NewLifecycleAPILogic(readScopeAdminCtx(), &svc.ServiceContext{
		DefaultDB:   db,
		ProjectRepo: &readScopeProjectRepo{row: repo.ProjectRecord{ID: projectID, SpaceID: "space-1"}},
		ModelStores: svc.ModelStores{AttachmentsModel: &screenshotAttachments{rows: []*model.Attachments{{
			EntityType: stakeholderDocumentEntityType, EntityId: projectID, FileName: "Project Wiki",
			FileUrl: "https://example.larksuite.com/wiki/wiki-token?create_from=copy_within_wiki",
		}, {EntityType: stakeholderDocumentEntityType, EntityId: projectID, FileName: "飞书文档", FileUrl: "https://example.larksuite.com/wiki/wiki-token#section"}}}},
		LarkOpenAPIClient:         client("general-app"),
		LarkDocumentOpenAPIClient: client(documentApp),
	})
	got, err := logic.AnalyzeProjectStakeholders(projectID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Documents != 1 || got.Readable != 1 || got.Skipped != 0 || got.LarkReadFailures != 0 {
		t.Fatalf("unexpected document result: %+v", got.ProjectStakeholderConclusion)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectStakeholderAnalysisPassesOnlyReadableProjectDocumentText(t *testing.T) {
	sources := projectStakeholderSources{
		Documents:                  []*model.Attachments{{Id: "good"}, {Id: "private", FileName: "待授权的 Lark 文档", FileUrl: "https://example.larksuite.com/docx/private"}},
		RequirementLeadBusinessIDs: []string{"lead", "lead"},
	}
	got, err := analyzeProjectStakeholderSources(context.Background(), sources, []string{"lead", "other"}, func(_ context.Context, doc *model.Attachments) (string, error) {
		if doc.Id == "private" {
			return "", errors.New("permission denied")
		}
		return "other handles APP", nil
	}, func(_ context.Context, texts []string) (projectStakeholderExtraction, error) {
		if !reflect.DeepEqual(texts, []string{"other handles APP"}) {
			t.Fatalf("model texts = %v", texts)
		}
		return projectStakeholderExtraction{Matches: []projectStakeholderMatch{{BusinessID: "other", Include: []string{"APP"}}}}, nil
	})
	if err != nil || got.Readable != 1 || len(got.SkippedDocuments) != 1 || len(got.Matches) != 1 || len(got.RequirementLeadBusinessIDs) != 2 {
		t.Fatalf("analysis = %#v, err = %v", got, err)
	}
	if !reflect.DeepEqual(got.SkippedDocuments, []ProjectStakeholderIssue{{Name: "待授权的 Lark 文档", Reason: "lark_unreadable"}}) {
		t.Fatalf("skip details = %+v", got.SkippedDocuments)
	}
}

func TestProjectStakeholderAnalysisKeepsRequirementLeadsWhenAIUnavailable(t *testing.T) {
	got, err := analyzeProjectStakeholderSources(context.Background(), projectStakeholderSources{
		Documents: []*model.Attachments{{Id: "good"}}, RequirementLeadBusinessIDs: []string{"lead"},
	}, []string{"lead"}, func(context.Context, *model.Attachments) (string, error) { return "text", nil },
		func(context.Context, []string) (projectStakeholderExtraction, error) {
			return projectStakeholderExtraction{}, errors.New("gateway unavailable")
		})
	if err != nil || !got.AIFailed || !reflect.DeepEqual(got.RequirementLeadBusinessIDs, []string{"lead"}) {
		t.Fatalf("analysis=%#v err=%v", got, err)
	}
}

func TestProjectStakeholderAnalysisUsesDedicatedISHExpert(t *testing.T) {
	const document = "示例组负责后端开发"
	const assignment = "以下业务线还需 QC：示例组负责后端开发"
	const actor = "63d6b26e-7c91-47ca-a8aa-9242d79538ad"
	const session = "test-session"
	const space = "574edc87-deaf-43e9-88aa-05788a25deed"
	const expert = "codrive_project_stakeholder_analysis"
	t.Setenv("AICP_PROJECT_STAKEHOLDER_EXPERT_KEY", expert)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Limen-Token") != "platform-token" ||
			r.Header.Get("X-Limen-Codrive-Token") != session {
			t.Error("expected platform token and current Codrive session")
		}
		if r.Header.Get("X-Gate-User-Id") != actor || r.Header.Get("X-Limen-Codrive-Space-Id") != space {
			http.Error(w, "actor or space denied", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/limen/api/v1/threads":
			fmt.Fprint(w, `{"thread_id":"stakeholder-thread"}`)
		case "/limen/api/v1/threads/stakeholder-thread/runs/stream":
			var body struct {
				Input struct {
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				} `json:"input"`
				Config struct {
					Configurable struct {
						ExpertMode      []string `json:"expert_mode"`
						ThinkingEnabled *bool    `json:"thinking_enabled"`
					} `json:"configurable"`
				} `json:"config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				!reflect.DeepEqual(body.Config.Configurable.ExpertMode, []string{expert}) {
				t.Errorf("wrong expert mode: %+v, err=%v", body, err)
			}
			if len(body.Input.Messages) == 0 {
				t.Error("missing expert input")
				http.Error(w, "missing expert input", http.StatusBadRequest)
				return
			}
			prompt := body.Input.Messages[0].Content
			for _, blocked := range []string{`"OTHER"`, `"HR"`, `"TS"`} {
				if strings.Contains(prompt, blocked) {
					t.Errorf("blocked role sent to expert: %s", blocked)
				}
			}
			for _, fact := range []string{`"roleCodes":[`, `"APPQC"`, `"subject"`, `"inProjectSpace":true`, `"spaceNames":["主站","国际"]`, `"path":"平台/示例业务线"`, `"responsibilityRowsBySubject":{"现货":["ROW-2"],"首页":["ROW-1","ROW-3"]}`, document} {
				if !strings.Contains(prompt, fact) {
					t.Errorf("missing expert input %q", fact)
				}
			}
			if thinking := body.Config.Configurable.ThinkingEnabled; thinking == nil || *thinking {
				t.Errorf("stakeholder extraction must disable thinking, got %v", thinking)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			snapshot := map[string]any{"messages": []map[string]any{{
				"type": "ai", "content": `{"sharedRoleScopes":[{"subjects":["示例组"],"include":["QC"],"evidence":"以下业务线还需 QC：示例组负责后端开发"}],"matches":[{"businessId":"demo","subject":"示例组","include":["BE"],"exclude":[],"evidence":"示例组负责后端开发"},{"businessId":"other","include":["BE"],"evidence":"示例业务线负责后端开发"}],"unmatched":[{"name":"同名业务线","evidence":"同名业务线负责后端开发","reason":"ambiguous_business"},{"name":"未入库业务线","evidence":"未入库业务线负责后端开发"},{"name":"虚构业务线","evidence":"示例业务线负责后端开发"}]}`,
			}}}
			payload, _ := json.Marshal(snapshot)
			fmt.Fprintf(w, "event: values\ndata: %s\n\n", payload)
		default:
			t.Errorf("unexpected ISH path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	conf := config.Config{Limen: config.LimenConf{
		BaseURL: server.URL, AssistantID: "assistant", Token: "platform-token",
		ProjectStakeholderExpertKey: "shared-environment-default", DailySummaryOrdinaryTextExpertKey: "daily-summary",
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	result, err := NewLifecycleAPILogic(ctx, &svc.ServiceContext{Config: conf}).
		extractProjectStakeholders(ctx, space, session, []CollaborationBusinessOption{
			{ID: "demo", Name: "示例业务线", Path: "平台/示例业务线", inProjectSpace: true, spaceNames: []string{"主站", "国际"}},
			{ID: "other", Name: "其他业务线"},
			{ID: "ambiguous", Name: "同名业务线"},
			{ID: "duplicate", Name: "同名业务线"},
		}, []string{assignment, "同名业务线负责后端开发", "未入库业务线负责后端开发", "【责任表】业务：交易所｜业务线：首页｜模块：现货列表\n【责任表】业务线：现货｜模块：APP\n【责任表】业务线：首页｜模块：通知"}, nil)
	if err != nil || len(result.Matches) != 1 || result.Matches[0].BusinessID != "demo" || result.Matches[0].Evidence != document || !reflect.DeepEqual(result.Matches[0].Include, []string{"BE", "QC"}) {
		t.Fatalf("analysis=%+v err=%v", result, err)
	}
	want := []ProjectStakeholderIssue{
		{Name: "其他业务线", Reason: "insufficient_evidence"},
		{Name: "同名业务线", Reason: "ambiguous_business"},
		{Name: "未入库业务线", Reason: "unmatched_business"},
	}
	if !reflect.DeepEqual(result.ReviewItems, want) {
		t.Fatalf("review items=%+v", result.ReviewItems)
	}
}

func TestProjectStakeholderConclusionStoresDiagnostics(t *testing.T) {
	conclusion := ProjectStakeholderConclusion{
		Skipped:          1,
		SkippedDocuments: []ProjectStakeholderIssue{{Name: "test.pdf", Reason: "unsupported_format"}},
		ReviewItems:      []ProjectStakeholderIssue{{Name: "Test payment team", Reason: "unmatched_business"}},
	}
	stored, err := bson.Marshal(conclusion)
	if err != nil {
		t.Fatal(err)
	}
	var latest ProjectStakeholderConclusion
	if err = bson.Unmarshal(stored, &latest); err != nil {
		t.Fatal(err)
	}
	output, err := json.Marshal(latest)
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]json.RawMessage
	if err = json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if string(response["skippedDocuments"]) != `[{"name":"test.pdf","reason":"unsupported_format"}]` ||
		string(response["reviewItems"]) != `[{"name":"Test payment team","reason":"unmatched_business"}]` {
		t.Fatalf("history response: %s", output)
	}
}

func TestStakeholderCatalogResolvesSpaceAndSuppressesCoveredReviews(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TABLE business (id text, name text, parent_id text, status text, deleted_at text)",
		"CREATE TABLE spaces (id text, name text)",
		"CREATE TABLE space_business (business_id text, space_id text, deleted_at text)",
		"INSERT INTO spaces VALUES ('p','项目空间'),('x','其他空间')",
		"INSERT INTO business VALUES ('a','社交',NULL,'ACTIVE',NULL),('b','社交',NULL,'ACTIVE',NULL),('c','行情',NULL,'ACTIVE',NULL),('d','交易',NULL,'ACTIVE',NULL),('e','合约','d','ACTIVE',NULL),('f','合约',NULL,'ACTIVE',NULL),('g','理财',NULL,'ACTIVE',NULL),('h','社交',NULL,'DISABLED',NULL)",
		"INSERT INTO space_business VALUES ('a','x',NULL),('a','p',NULL),('b','x',NULL),('b','p','deleted'),('e','p',NULL),('f','p',NULL)",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := collaborationBusinessCatalog(db, "p")
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{"社交负责改造。行情负责验收。合约负责联调。交易/合约负责适配。理财负责接入。新团队负责回归。"}
	unmatched := []stakeholderUnmatched{{Name: "合约", Evidence: "合约负责联调", Reason: "ambiguous_business"}, {Name: "理财", Evidence: "理财负责接入"}, {Name: "新团队", Evidence: "新团队负责回归"}}
	got := groundStakeholderResponse([]projectStakeholderMatch{{BusinessID: "c", Evidence: "无效引文"}, {BusinessID: "e", Evidence: "交易/合约负责适配"}, {BusinessID: "a", Evidence: "社交负责改造"}}, unmatched, catalog, texts, []string{"c", "g"})
	var ids []string
	for _, match := range got.Matches {
		ids = append(ids, match.BusinessID)
	}
	if added := mergeProjectStakeholderBusinesses(nil, ids, []string{"c", "g"}, catalog, ""); !reflect.DeepEqual(added, []string{"e", "a"}) {
		t.Fatalf("suggestions = %v", added)
	}
	for _, tc := range []struct {
		name                     string
		document, existing, want []string
	}{
		{"parent and child across sources", []string{"d", "a"}, nil, []string{"d", "a"}},
		{"existing parent covers child", nil, []string{"d"}, []string{}},
		{"only child and unrelated same-name line", []string{"f"}, nil, []string{"e", "f"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			added := mergeProjectStakeholderBusinesses([]string{"e"}, tc.document, tc.existing, catalog, "")
			if !reflect.DeepEqual(added, tc.want) {
				t.Fatalf("new business lines = %v, want %v", added, tc.want)
			}
		})
	}
	want := []ProjectStakeholderIssue{{Name: "合约", Reason: "ambiguous_business"}, {Name: "新团队", Reason: "unmatched_business"}}
	if !reflect.DeepEqual(got.ReviewItems, want) {
		t.Fatalf("review = %+v", got.ReviewItems)
	}
}

func TestStakeholderRequiresCatalogIDAndSourceQuote(t *testing.T) {
	catalog := []CollaborationBusinessOption{{ID: "d", Name: "DATA"}}
	got := groundStakeholderResponse([]projectStakeholderMatch{
		{BusinessID: "absent", Evidence: "大数据侧负责验收"},
		{BusinessID: "d", Evidence: "大数据侧批准上线"},
	}, nil, catalog, []string{"大数据侧负责验收"}, nil)
	want := []ProjectStakeholderIssue{{Name: "业务线名称待确认", Reason: "unmatched_business"}, {Name: "DATA", Reason: "insufficient_evidence"}}
	if len(got.Matches) != 0 || !reflect.DeepEqual(got.ReviewItems, want) {
		t.Fatalf("invalid suggestions: %+v", got)
	}
}

func TestStakeholderKeepsExpertSemanticDecision(t *testing.T) {
	catalog := []CollaborationBusinessOption{{ID: "a", Name: "首页体验"}, {ID: "d", Name: "DATA"}}
	const quote = "首屏组负责本期启动页适配"
	got := groundStakeholderResponse([]projectStakeholderMatch{{BusinessID: "a", Subject: "首屏组", Evidence: quote}}, []stakeholderUnmatched{{Name: "大数据侧", Evidence: "大数据侧负责验收"}}, catalog, []string{quote, "大数据侧负责验收"}, nil)
	if len(got.Matches) != 1 || got.Matches[0].BusinessID != "a" || len(got.ReviewItems) != 1 || got.ReviewItems[0].Name != "大数据侧" {
		t.Fatalf("expert decisions changed: %+v", got)
	}
}

func TestStakeholderIdenticalBodiesSharePromptBudget(t *testing.T) {
	body := strings.Repeat("文", maxStakeholderPromptRunes/2)
	bodies := map[string]string{"z": body, "copy": body, "a": "另一份文档"}
	check := func(order []string) []string {
		var docs []*model.Attachments
		for _, id := range order {
			docs = append(docs, &model.Attachments{Id: id})
		}
		var inputs []string
		got, err := analyzeProjectStakeholderSources(context.Background(), projectStakeholderSources{Documents: docs}, []string{"id"}, func(_ context.Context, d *model.Attachments) (string, error) { return bodies[d.Id], nil }, func(_ context.Context, texts []string) (projectStakeholderExtraction, error) {
			inputs = texts
			return projectStakeholderExtraction{}, nil
		})
		if err != nil || got.Readable != 3 || len(got.SkippedDocuments) != 0 || len(inputs) != 2 {
			t.Fatalf("read=%d skipped=%v input count=%d err=%v", got.Readable, got.SkippedDocuments, len(inputs), err)
		}
		return inputs
	}
	if !reflect.DeepEqual(check([]string{"z", "copy", "a"}), check([]string{"a", "copy", "z"})) {
		t.Fatal("input changed after reordering attachments")
	}
}

func TestStakeholderRejectsWrongBusinessAndUnknownRole(t *testing.T) {
	catalog := []CollaborationBusinessOption{{ID: "a", Name: "资产"}, {ID: "s", Name: "现货"}}
	for _, q := range []string{"本期付款接口仅由资产负责", "【责任表】业务线：资产｜模块：现货接口"} {
		got := groundStakeholderResponse([]projectStakeholderMatch{{BusinessID: "s", Evidence: q}}, nil, catalog, []string{q}, nil)
		if len(got.Matches) > 0 || len(got.ReviewItems) != 1 {
			t.Errorf("wrong recommendation for %q: %+v", q, got)
		}
	}
	for _, m := range []projectStakeholderMatch{{BusinessID: "s", Include: []string{"客户端测试人员"}}, {BusinessID: "s", Exclude: []string{"未知角色"}}} {
		if got := filterStakeholderRoles("s", []repo.CollaborationRole{{RoleKey: "PD"}, {RoleKey: "BE"}}, []projectStakeholderMatch{m}); len(got) != 0 {
			t.Errorf("unknown role widened scope: %+v", got)
		}
	}
}

func TestStakeholderEvidenceIdentifiesResponsibleDocument(t *testing.T) {
	const quote = "现货"
	sources := projectStakeholderSources{Documents: []*model.Attachments{{Id: "1", FileName: "资产分工"}, {Id: "2", FileName: "现货分工"}}}
	texts := map[string]string{"1": "【责任表】业务线：资产｜模块：现货", "2": "【责任表】业务线：现货｜模块：适配"}
	got, err := analyzeProjectStakeholderSources(context.Background(), sources, []string{"spot"}, func(_ context.Context, d *model.Attachments) (string, error) { return texts[d.Id], nil }, func(_ context.Context, docs []string) (projectStakeholderExtraction, error) {
		return groundStakeholderResponse([]projectStakeholderMatch{{BusinessID: "spot", Subject: quote, Evidence: quote, Include: []string{"未知"}}}, nil, []CollaborationBusinessOption{{ID: "spot", Name: quote}}, docs, nil), nil
	})
	if err != nil || len(got.Matches) != 1 || got.Matches[0].document != "现货分工" || !reflect.DeepEqual(got.ReviewItems, []ProjectStakeholderIssue{{Name: quote, Reason: "unknown_role"}}) {
		t.Fatalf("evidence and role review: %+v err=%v", got, err)
	}
	conflict := groundStakeholderResponse([]projectStakeholderMatch{{BusinessID: "spot", Subject: "资产", Evidence: "本期付款接口仅由资产负责"}}, nil, []CollaborationBusinessOption{{ID: "asset", Name: "资产"}, {ID: "spot", Name: "现货"}}, []string{"本期付款接口仅由资产负责"}, nil)
	if len(conflict.Matches) != 0 || !reflect.DeepEqual(conflict.ReviewItems, []ProjectStakeholderIssue{{Name: "现货", Reason: "subject_conflict"}}) {
		t.Fatalf("mismatched source subject: %+v", conflict)
	}
}

func TestStakeholderCitedResponsibilityRow(t *testing.T) {
	docs := []string{"【责任表】业务线：首页｜模块：理财列表\n【责任表】业务线：理财｜模块：理财｜优先级：P1"}
	catalog := []CollaborationBusinessOption{{ID: "earn", Name: "理财"}}
	for _, tc := range []struct {
		citation string
		want     int
	}{{"ROW-2", 1}, {"ROW-1", 0}, {"ROW-3", 0}} {
		got := groundStakeholderResponse([]projectStakeholderMatch{{BusinessID: "earn", Subject: "理财", Evidence: tc.citation}}, nil, catalog, docs, nil)
		if len(got.Matches) != tc.want || (tc.want == 1 && got.Matches[0].Evidence != "【责任表】业务线：理财｜模块：理财｜优先级：P1") {
			t.Errorf("%s: %+v", tc.citation, got)
		}
	}
}

func groundStakeholderResponse(matches []projectStakeholderMatch, unmatched []stakeholderUnmatched, catalog []CollaborationBusinessOption, texts, covered []string) projectStakeholderExtraction {
	_, rows, _ := stakeholderCitations(texts)
	return groundStakeholderCandidates(context.Background(), rows, matches, unmatched, catalog, texts, covered)
}

func TestStakeholderSharedRolesRespectListAndLocalExceptions(t *testing.T) {
	scope := "以下业务线需要 PMO、FE、QC、APP、APP QC，其他不涉及\n1、社交\n2、理财（本次不参与 FE）"
	docs := []string{scope + "\n另一节：资产负责清算", "打金狗负责接入"}
	matches := []projectStakeholderMatch{{BusinessID: "s", Subject: "社交", Evidence: "1、社交", Include: []string{"APP"}}, {BusinessID: "e", Subject: "理财", Evidence: "2、理财（本次不参与 FE）", Exclude: []string{"FE"}}, {BusinessID: "a", Subject: "资产", Evidence: "资产负责清算", Include: []string{"PD"}}}
	applyStakeholderRoleScopes(matches, []stakeholderRoleScope{{Evidence: scope, Subjects: []string{"社交", "理财", "资产"}, Include: []string{"PMO", "FE", "QC", "APP", "APPQC"}}, {Evidence: "另一份文档中虚构的角色说明", Subjects: []string{"社交"}, Include: []string{"PD"}}}, docs)
	pool := []repo.CollaborationRole{{RoleKey: "APP"}, {RoleKey: "APPQC"}, {RoleKey: "FE"}, {RoleKey: "PD"}, {RoleKey: "PMO"}, {RoleKey: "QC"}}
	for id, want := range map[string][]string{"s": {"APP", "APPQC", "FE", "PMO", "QC"}, "e": {"APP", "APPQC", "PMO", "QC"}, "a": {"PD"}} {
		var got []string
		for _, role := range filterStakeholderRoles(id, pool, matches) {
			got = append(got, role.RoleKey)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v want %v", id, got, want)
		}
	}
}

func TestStakeholderExistingBusinessOnlyOffersAdditions(t *testing.T) {
	saved := []repo.CollaborationRole{{RoleKey: "QCO", Users: []string{"saved", "also-owner"}}, {RoleKey: "FE"}}
	predicted := []repo.CollaborationRole{{RoleKey: "QC", Users: []string{"also-owner", "new"}}, {RoleKey: "FE"}, {RoleKey: "PD", Users: []string{}}}
	want := []repo.CollaborationRole{{RoleKey: "QC", Users: []string{"new"}}, {RoleKey: "PD", Users: []string{}}}
	got := stakeholderRoleAdditions(predicted, saved)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("additions: %+v", got)
	}
	if got := stakeholderRoleAdditions(saved, saved); len(got) != 0 {
		t.Fatalf("duplicate recommendations: %+v", got)
	}
}
