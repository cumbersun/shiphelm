package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestWorkflowPublishedResourcesReuseCLI(t *testing.T) {
	calls := 0
	h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
		return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
			calls++
			if kind != "skill" || id != "skill" {
				t.Fatalf("unexpected lookup %s %s", kind, id)
			}
			return lc.InstructionSnapshot{ID: id, Name: "已授权 Skill", Package: &protocol.SkillRef{SkillID: id, Version: "v1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "package"}}, nil
		}
	}}
	node := we.Node{Capabilities: &we.Capabilities{Skills: []we.SkillBinding{{SkillID: "skill"}}, Agents: []we.AgentConfig{{ID: "a", Name: "审查", Instruction: "发布指令一"}, {ID: "b", Name: "完善", Instruction: "发布指令二"}}}}
	node.Capabilities.Agents[0].Capabilities.Skills = []we.SkillBinding{{SkillID: "skill"}}
	p, ok := h.prepareWorkflow(httptest.NewRequest("POST", "/", nil), httptest.NewRecorder(), "user", node, lc.RequestSelection{})
	if !ok || calls != 1 || len(p.Skills) != 1 || !strings.Contains(p.Prompt, "发布指令一") || !strings.Contains(p.Prompt, "发布指令二") {
		t.Fatalf("resources not reused: %+v calls=%d", p, calls)
	}

}

func TestWorkflowReusesCLIErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{lc.ErrImageBinding, 409, "image_binding_mismatch"}, {lc.ErrProviderLocked, 409, "provider_locked"}, {lc.ErrConversationNotFound, 404, "conversation_not_found"}, {lc.ErrPermissionGateway, 409, "permission_gateway_upgrade"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeWorkflowExecutionError(httptest.NewRequest("POST", "/", nil), rec, tc.err)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			ordinary := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"content":"test","client_request_id":"00000000-0000-0000-0000-000000000031"}`))
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
			NewExecutionHandler(&executionServiceFake{err: tc.err}).PostMessage(ordinary, req)
			if ordinary.Code != rec.Code || !strings.Contains(ordinary.Body.String(), tc.code) {
				t.Fatalf("ordinary and workflow differ: %s / %s", ordinary.Body.String(), rec.Body.String())
			}

		})
	}
}

func TestWorkflowDocumentPromptMakesPinnedDeliveryExplicit(t *testing.T) {
	for _, delivery := range []string{"", "INLINE", "MATERIALS"} {
		node := we.Node{Outputs: []we.OutputDeclaration{{ID: "text", Type: "MARKDOWN", Name: "当前节点输出", Delivery: delivery}}}
		prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "生成文件")
		effective := "MATERIALS"
		if !strings.Contains(prompt, `"delivery":"`+effective+`"`) || !strings.Contains(prompt, "不得自行切换交付方式") || !strings.Contains(prompt, "不要复制声明中的 name、delivery") {
			t.Fatal(prompt)
		}
		if node.Outputs[0].Delivery != delivery {
			t.Fatal("mutated pinned node")
		}
	}
}

func TestWorkflowDocumentPromptUsesAutomaticRegistration(t *testing.T) {
	node := we.Node{Outputs: []we.OutputDeclaration{{ID: "docs", Type: "MARKDOWN", Delivery: "MATERIALS"}}}
	prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "检索上下文")
	if !strings.Contains(prompt, "通过登记工具提交文件引用") || strings.Contains(prompt, "Markdown 链接作为登记证据") {
		t.Fatal("registration still depends on prose links")
	}
}

func TestWorkflowFormPromptDoesNotEncouragePartialSuggestions(t *testing.T) {
	node := we.Node{Instruction: "按配置给出建议", Outputs: []we.OutputDeclaration{{ID: "form", Type: "FORM"}}}
	prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "给出建议")
	if strings.Contains(prompt, "可只建议部分字段") {
		t.Fatal("form prompt still encourages partial suggestions")
	}
	for _, required := range []string{"按配置给出建议", "只返回 aiEnabled=true 的字段", "{value,reason}", "workflow-result"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("missing form instruction %q", required)
		}
	}
}

func TestWorkflowPromptKeepsConfiguredBusinessInstructions(t *testing.T) {
	for _, kind := range []string{"FORM", "MARKDOWN", "human-check"} {
		t.Run(kind, func(t *testing.T) {
			n := we.Node{Instruction: "业务规则由配置决定", CheckInstruction: "核对任务信息", Outputs: []we.OutputDeclaration{{ID: "out", Type: kind, Delivery: "MATERIALS"}}}
			if kind == "human-check" {
				n.Type = kind
			}
			p := workflowPrompt(n, we.Snapshot{}, we.Values{}, "i", "s", 1, "继续")
			if kind == "human-check" {
				if !strings.Contains(p, n.CheckInstruction) || strings.Contains(p, "协助用户审阅所选文档") || !strings.Contains(p, "不执行上传、确认或任务完成") {
					t.Fatal(p)
				}
			} else if !strings.Contains(p, "可以正常回复说明") || !strings.Contains(p, n.Instruction) || (kind == "FORM" && !strings.Contains(p, "workflow-result")) {
				t.Fatal(p)
			}
		})
	}
}

func TestWorkflowDocumentPromptScopesDeliveryRules(t *testing.T) {
	for _, deliveries := range [][]string{{"MATERIALS"}, {"INLINE"}, {""}, {"MATERIALS", "INLINE"}} {
		n := we.Node{}
		materials, inline := false, false
		for _, d := range deliveries {
			n.Outputs = append(n.Outputs, we.OutputDeclaration{ID: d, Type: "MARKDOWN", Delivery: d})
			materials = true
		}
		p := workflowPrompt(n, we.Snapshot{}, we.Values{}, "i", "s", 1, "生成文档")
		if strings.Contains(p, "MATERIALS 必须") != materials || strings.Contains(p, "INLINE 必须") != inline || strings.Contains(p, "localFileRef 必须") != materials {
			t.Fatal(p)
		}
	}
}

func TestWorkflowFilePromptUsesMaterialsAndNodeFormat(t *testing.T) {
	for _, delivery := range []string{"", "INLINE", "MATERIALS"} {
		n := we.Node{Instruction: "所有文件生成 HTML 格式", Outputs: []we.OutputDeclaration{{ID: "docs", Type: "FILE", Delivery: delivery}}}
		p := workflowPrompt(n, we.Snapshot{}, we.Values{}, "i", "s", 1, "生成")
		if strings.Contains(p, "INLINE") || !strings.Contains(p, `"delivery":"MATERIALS"`) || !strings.Contains(p, "MATERIALS 必须") || !strings.Contains(p, n.Instruction) || strings.Contains(p, "plan-唯一版本.md") {
			t.Fatal(p)
		}
		if n.Outputs[0].Delivery != delivery {
			t.Fatal("mutated published declaration")
		}
	}
}

func TestWorkflowManualResourcesAppendAndValidate(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprint("legacy=", legacy), func(t *testing.T) {
			calls := map[string]int{}
			h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
				return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
					calls[kind+":"+id]++
					if id == "forbidden" {
						return lc.InstructionSnapshot{}, lc.ErrContextForbidden
					}
					if id == "missing" {
						return lc.InstructionSnapshot{ID: id}, nil
					}
					if kind == "agent" {
						return lc.InstructionSnapshot{ID: id, Name: id, Content: "instruction-" + id, SkillIDs: []string{"shared"}}, nil
					}
					return lc.InstructionSnapshot{ID: id, Name: id, Package: &protocol.SkillRef{SkillID: id, Version: "v1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: id}}, nil
				}
			}}
			node := we.Node{AgentID: "fixed", SkillIDs: []string{"shared"}}
			if !legacy {
				node.Capabilities = &we.Capabilities{Skills: []we.SkillBinding{{SkillID: "shared"}}, Agents: []we.AgentConfig{{ID: "fixed", Name: "fixed", Instruction: "instruction-fixed"}}}
			}
			selection := lc.RequestSelection{AgentID: "manual", SkillIDs: []string{"shared", "extra"}}
			p, ok := h.prepareWorkflow(httptest.NewRequest("POST", "/", nil), httptest.NewRecorder(), "u", node, selection)
			if !ok || !strings.Contains(p.Prompt, "instruction-fixed") || !strings.Contains(p.Prompt, "instruction-manual") || len(p.Skills) != 2 || calls["skill:shared"] != 1 {
				t.Fatalf("append failed: %+v calls=%v", p, calls)
			}
			var meta struct {
				Selection lc.RequestSelection `json:"selection"`
			}
			if err := json.Unmarshal(p.Meta, &meta); err != nil {
				t.Fatal(err)
			}
			if meta.Selection.AgentID != "manual" || !reflect.DeepEqual(meta.Selection.SkillIDs, selection.SkillIDs) {
				t.Fatal("editable selection leaked configured resources", string(p.Meta))
			}
			rec := httptest.NewRecorder()
			_, ok = h.prepareWorkflow(httptest.NewRequest("POST", "/", nil), rec, "u", node, lc.RequestSelection{AgentID: "forbidden"})
			if ok || rec.Code != 400 {
				t.Fatal("unauthorized manual Agent accepted")
			}
			for _, invalid := range []lc.RequestSelection{{SkillIDs: []string{"forbidden"}}, {SkillIDs: []string{"missing"}}, {AgentID: "missing"}} {
				rec := httptest.NewRecorder()
				if _, accepted := h.prepareWorkflow(httptest.NewRequest("POST", "/", nil), rec, "u", node, invalid); accepted || rec.Code != 400 {
					t.Fatal("invalid manual resource accepted", invalid)
				}
			}
			rec = httptest.NewRecorder()
			_, ok = h.prepareWorkflow(httptest.NewRequest("POST", "/", nil), rec, "u", node, lc.RequestSelection{SkillIDs: []string{"1", "2", "3", "4", "5", "6", "7", "8"}})
			if ok || rec.Code != 400 {
				t.Fatal("combined skill limit bypassed")
			}
		})
	}
}

func TestWorkflowConversationResourcesOnlyOnFirstTurn(t *testing.T) {
	for _, prior := range []bool{false, true} {
		t.Run(fmt.Sprint(prior), func(t *testing.T) {
			db, mock, closeDB := newAgentCredentialHandlerMockDB(t)
			defer closeDB()
			mock.ExpectQuery("SELECT count.*local_conversation_messages").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(map[bool]int{false: 0, true: 1}[prior]))
			node := we.Node{AgentID: "fixed", SkillIDs: []string{"fixed-skill"}, Instruction: "node instruction"}
			got, err := workflowConversationResources(db, node, "conversation", "")
			if err != nil {
				t.Fatal(err)
			}
			if prior && (got.AgentID != "" || len(got.SkillIDs) != 0 || got.Capabilities != nil) {
				t.Fatal("configured abilities repeated", got)
			}
			if !prior && got.AgentID != "fixed" {
				t.Fatal("first turn lost abilities")
			}
			if got.Instruction != node.Instruction || node.AgentID != "fixed" {
				t.Fatal("node configuration mutated")
			}
		})
	}
}

func (h *ExecutionHandler) prepareWorkflow(r *http.Request, w http.ResponseWriter, user string, node we.Node, selection lc.RequestSelection) (lc.PreparedRequestContext, bool) {
	prepared, err := h.resolveWorkflowResources(r, user, node, selection)
	if err != nil {
		writeWorkflowExecutionError(r, w, err)
		return prepared, false
	}
	return prepared, true
}

func TestWorkflowRequestResourceRemovalDoesNotChangePublication(t *testing.T) {
	h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
		return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
			if kind == "agent" {
				return lc.InstructionSnapshot{ID: id, Name: id, Content: "manual instruction", SkillIDs: []string{"manual-skill"}}, nil
			}
			return lc.InstructionSnapshot{ID: id, Name: id, Package: &protocol.SkillRef{SkillID: id, Version: "v1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "package"}}, nil
		}
	}}
	node := we.Node{Capabilities: &we.Capabilities{Skills: []we.SkillBinding{{SkillID: "fixed"}}, Agents: []we.AgentConfig{{ID: "a", Name: "A", Instruction: "configured A"}, {ID: "b", Name: "B", Instruction: "configured B"}}}}
	node.Capabilities.Agents[1].Capabilities.Skills = []we.SkillBinding{{SkillID: "fixed"}}
	before, _ := json.Marshal(node)
	var selection lc.RequestSelection
	if err := json.Unmarshal([]byte(`{"excluded_workflow_agent_ids":["a"],"excluded_workflow_skill_ids":["fixed"],"agent_id":"manual"}`), &selection); err != nil {
		t.Fatal(err)
	}
	got, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", node, selection)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Prompt, "configured A") || !strings.Contains(got.Prompt, "configured B") || !strings.Contains(got.Prompt, "manual instruction") {
		t.Fatalf("wrong agent inclusion: %s", got.Prompt)
	}
	if len(got.Skills) != 1 || got.Skills[0].SkillID != "manual-skill" {
		t.Fatalf("excluded skill still resolved: %+v", got.Skills)
	}
	after, _ := json.Marshal(node)
	if string(before) != string(after) {
		t.Fatal("publication mutated")
	}
	next, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", node, lc.RequestSelection{})
	if err != nil || !strings.Contains(next.Prompt, "configured A") || len(next.Skills) != 1 {
		t.Fatal("removal persisted to another request", err)
	}
}

func TestWorkflowLegacyResourceExclusions(t *testing.T) {
	h := &ExecutionHandler{}
	node := we.Node{AgentID: "old-agent", SkillIDs: []string{"old-skill"}}
	selection := lc.RequestSelection{ExcludedWorkflowAgentIDs: []string{"old-agent"}, ExcludedWorkflowSkillIDs: []string{"old-skill"}}
	got, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", node, selection)
	if err != nil || got.Prompt != "" || len(got.Skills) != 0 {
		t.Fatal("legacy resources not excluded", got, err)
	}
	var meta struct {
		Selection lc.RequestSelection `json:"selection"`
	}
	if err := json.Unmarshal(got.Meta, &meta); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(meta.Selection, selection) {
		t.Fatal("retry selection lost", meta.Selection)
	}
	if node.AgentID != "old-agent" || node.SkillIDs[0] != "old-skill" {
		t.Fatal("legacy node changed")
	}
}

func TestWorkflowDocumentUpdatePrompt(t *testing.T) {
	p := workflowPrompt(we.Node{Outputs: []we.OutputDeclaration{{ID: "doc", Type: "FILE"}}}, we.Snapshot{}, we.Values{}, "i", "s", 1, "修改当前文件")
	for _, rule := range []string{"operation=update", "materialId", "expectedContentVersion", "必须原地修改", "protected=true", "operation=create"} {
		if !strings.Contains(p, rule) {
			t.Fatalf("missing update rule %s", rule)
		}
	}
	if strings.Contains(p, "使用唯一版本文件名，避免覆盖") {
		t.Fatal("still forces a file per turn")
	}
}

func TestHistoricalFileDeclarationsUseToolArguments(t *testing.T) {
	for _, kind := range []string{"TEXT", "MARKDOWN", "HTML"} {
		for _, delivery := range []string{"", "INLINE", "MATERIALS"} {
			node := we.Node{Outputs: []we.OutputDeclaration{{ID: "original", Type: kind, Delivery: delivery, Name: "文档"}}}
			prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "i", "s", 1, "同时生成 md 和 html")
			var docs []we.DocumentResult
			sample := strings.Split(strings.Split(prompt, "```json\n")[1], "\n```")[0]
			if err := json.Unmarshal([]byte(sample), &docs); err != nil || len(docs) != 1 || docs[0].Type != "FILE" || docs[0].OutputID != "original" || len(docs[0].Materials) != 1 {
				t.Fatalf("invalid tool arguments: %s", sample)
			}

			if node.Outputs[0].Type != kind || node.Outputs[0].Delivery != delivery {
				t.Fatal("changed historical declaration")
			}
		}
	}
}

func TestWorkflowMaterialDetailsPromptIsGenericAndExcludesForms(t *testing.T) {
	n := we.Node{Outputs: []we.OutputDeclaration{{ID: "docs", Type: "FILE"}}}
	p := workflowPrompt(n, we.Snapshot{}, we.Values{}, "i", "s", 1, "继续")
	for _, required := range []string{"metadata", "detailFields", "expectedContentVersion", "不带 localFileRef", "字段名、标签、说明内容及是否展示仅由产物规则决定"} {
		if !strings.Contains(p, required) {
			t.Fatalf("missing %s", required)
		}
	}
	for _, forbidden := range []string{"relevance", "关联说明", "requirements-v2"} {
		if strings.Contains(p, forbidden) {
			t.Fatalf("business field in common prompt: %s", forbidden)
		}
	}
	n.Outputs[0].Type = "FORM"
	p = workflowPrompt(n, we.Snapshot{}, we.Values{}, "i", "s", 1, "继续")
	if strings.Contains(p, "detailFields") {
		t.Fatal("material display leaked into form protocol")
	}
}

func TestDocumentPromptOnlyUsesRegistrationTool(t *testing.T) {
	p := workflowPrompt(we.Node{Outputs: []we.OutputDeclaration{{ID: "doc", Type: "FILE"}}}, we.Snapshot{}, we.Values{}, "i", "s", 1, "生成")
	if strings.Contains(p, "workflow-result") || !strings.Contains(p, "platform.register_artifact") || !strings.Contains(p, "完整替换") {
		t.Fatal(p)
	}
}

func TestWorkflowSourceAgentUsesCurrentHubContentOnlyOnFirstTurn(t *testing.T) {
	var node we.Node
	if err := json.Unmarshal([]byte(`{"capabilities":{"agents":[{"id":"local","sourceAgentId":"hub","name":"old","instruction":"obsolete instruction","capabilities":{"skills":[{"skillId":"obsolete"}]}},{"id":"inline","name":"Inline","instruction":"inline instruction"}]}}`), &node); err != nil {
		t.Fatal(err)
	}
	revision := "v2"
	unavailable := false
	h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
		return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
			if kind == "agent" && id == "hub" {
				if unavailable {
					return lc.InstructionSnapshot{}, lc.ErrContextForbidden
				}
				return lc.InstructionSnapshot{ID: id, Name: "current", Version: revision, Content: "current instruction " + revision, SkillIDs: []string{revision}}, nil
			}
			if kind != "skill" || id != revision {
				return lc.InstructionSnapshot{}, lc.ErrContextInactive
			}
			return lc.InstructionSnapshot{ID: id, Name: id, Package: &protocol.SkillRef{SkillID: id, Version: revision, Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}}, nil
		}
	}}
	for _, version := range []string{"v2", "v3"} {
		revision = version
		db, mock, closeDB := newAgentCredentialHandlerMockDB(t)
		prior := 0
		if version == "v3" {
			prior = 1
		}
		mock.ExpectQuery("SELECT count.*local_conversation_messages").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(prior))
		got, err := h.prepareWorkflowTurn(httptest.NewRequest("POST", "/", nil), "user", db, node, lc.RequestSelection{}, "conversation", "")
		if prior > 0 {
			var automatic lc.InstructionSnapshot
			if decodeErr := json.Unmarshal(got.Agent, &automatic); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if err != nil || strings.Contains(got.Prompt, "instruction") || len(got.Skills) != 0 || automatic.ID != "" || automatic.Content != "" {
				t.Fatalf("follow-up repeated automatic resources: %+v %v", got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			closeDB()
			continue
		}
		if err != nil || !strings.Contains(got.Prompt, "current instruction "+version) || strings.Contains(got.Prompt, "obsolete") || len(got.Skills) != 1 || got.Skills[0].SkillID != version {
			t.Fatalf("stale resources: %+v %v", got, err)
		}
		if strings.Contains(got.Prompt, "inline instruction") != (prior == 0) {
			t.Fatal("inline agent first-turn behavior changed")
		}
		var snapshot lc.InstructionSnapshot
		if err := json.Unmarshal(got.Agent, &snapshot); err != nil || !strings.Contains(snapshot.Version, "hub@"+version) || !strings.Contains(snapshot.Content, "current instruction "+version) {
			t.Fatalf("missing per-turn snapshot: %s", got.Agent)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
		closeDB()
	}
	unavailable = true
	if _, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", node, lc.RequestSelection{}); err == nil {
		t.Fatal("unavailable source silently reused copied instructions")
	}
	if _, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", node, lc.RequestSelection{ExcludedWorkflowAgentIDs: []string{"local"}}); err != nil {
		t.Fatal("excluded source was resolved", err)
	}
	unavailable = false
	display, err := resolveWorkflowAgentReferences(context.Background(), node, h.contextResolver(httptest.NewRequest("GET", "/", nil), "user"))
	if err != nil || display.Capabilities.Agents[0].Name != "current" || display.Capabilities.Agents[0].SourceAgentVersion != revision || display.Capabilities.Agents[0].Capabilities.Skills[0].SkillID != revision {
		t.Fatalf("stale display config: %+v %v", display, err)
	}
	got, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", node, lc.RequestSelection{ExcludedWorkflowSkillIDs: []string{revision}})
	if err != nil || len(got.Skills) != 0 || !strings.Contains(got.Prompt, "current instruction") {
		t.Fatalf("latest skill exclusion lost: %+v %v", got, err)
	}
	if node.Capabilities.Agents[0].Instruction != "obsolete instruction" {
		t.Fatal("published configuration mutated")
	}
}

func TestWorkflowAgentSnapshotUsesActualNames(t *testing.T) {
	h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
		return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
			return lc.InstructionSnapshot{ID: id, Name: map[string]string{"hub": "上下文检索agent-local", "manual": "手动审查"}[id], Content: "agent instructions"}, nil
		}
	}}
	for _, tc := range []struct {
		name   string
		agents []we.AgentConfig
		manual string
		want   string
	}{
		{"single", []we.AgentConfig{{ID: "local", SourceAgentID: "hub", Name: "旧名称"}}, "", "上下文检索agent-local"},
		{"multiple", []we.AgentConfig{{ID: "local", SourceAgentID: "hub"}, {ID: "inline", Name: "方案编写", Instruction: "write document"}}, "", "上下文检索agent-local、方案编写"},
		{"manual combined", []we.AgentConfig{{ID: "local", SourceAgentID: "hub"}}, "manual", "上下文检索agent-local、手动审查"},
		{"manual only", nil, "manual", "手动审查"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := h.resolveWorkflowResources(httptest.NewRequest("POST", "/", nil), "user", we.Node{Capabilities: &we.Capabilities{Agents: tc.agents}}, lc.RequestSelection{AgentID: tc.manual})
			if err != nil {
				t.Fatal(err)
			}
			var snapshot lc.InstructionSnapshot
			if err := json.Unmarshal(p.Agent, &snapshot); err != nil {
				t.Fatal(err)
			}
			var meta struct {
				Agent lc.InstructionSnapshot `json:"agent"`
			}
			if err := json.Unmarshal(p.Meta, &meta); err != nil {
				t.Fatal(err)
			}
			if snapshot.Name != tc.want || meta.Agent.Name != tc.want || !strings.Contains(p.Prompt, "Selected agent: "+tc.want) {
				t.Fatalf("wrong displayed/prompt name: snapshot=%q meta=%q", snapshot.Name, meta.Agent.Name)
			}
		})
	}
}

func TestWorkflowPromptRestrictsImplicitSkills(t *testing.T) {
	for _, kind := range []string{"FORM", "FILE", "human-check"} {
		t.Run(kind, func(t *testing.T) {
			node := we.Node{Outputs: []we.OutputDeclaration{{ID: "output", Type: kind}}}
			if kind == "human-check" {
				node.Type = kind
			}
			prompt := workflowPrompt(node, we.Snapshot{}, we.Values{}, "instance", "step", 1, "继续处理")
			for _, rule := range []string{"仅允许使用平台在本会话中显式加载的 Skills", "不得自行搜索、发现、读取或调用其他 Skills", "本会话未显式加载任何 Skill 时", "不要因后续轮次未重复附带 Skill 而自行补充", "正常读取业务文档、代码或调用已授权工具"} {
				if !strings.Contains(prompt, rule) {
					t.Errorf("missing skill constraint: %s", rule)
				}
			}
			if !strings.HasSuffix(prompt, "继续处理") {
				t.Fatal("user message changed")
			}
		})
	}
}
