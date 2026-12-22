package handler

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExecutionSelectedContextHTTPContract(t *testing.T) {
	for _, denied := range []bool{false, true} {
		service := &executionServiceFake{}
		handler := NewExecutionHandler(service)
		handler.contextResolver = func(_ *http.Request, user string) localconversation.InstructionResolver {
			if user != "owner" {
				t.Fatal("not authenticated user")
			}
			return func(_ context.Context, kind, id string) (localconversation.InstructionSnapshot, error) {
				if denied {
					return localconversation.InstructionSnapshot{}, errors.New("forbidden")
				}
				if kind == "skill" {
					return localconversation.InstructionSnapshot{ID: id, Name: kind, Package: &protocol.SkillRef{SkillID: id, Version: "1", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}}, nil
				}
				return localconversation.InstructionSnapshot{ID: id, Name: kind, Content: "server instruction " + id, SkillIDs: []string{"skill"}}, nil
			}
		}
		req := httptest.NewRequest("POST", "/api/execution/conversations", strings.NewReader(`{"initial_content":"hello","client_request_id":"00000000-0000-0000-0000-000000000031","agent_id":"agent"}`))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
		rec := httptest.NewRecorder()
		handler.CreateConversation(rec, req)
		if denied {
			if rec.Code != 400 || service.gotUser != "" {
				t.Fatal("unauthorized run created")
			}
			continue
		}
		if rec.Code != 201 || !strings.Contains(service.gotCreate.RequestContext.Prompt, "server instruction agent") || len(service.gotCreate.RequestContext.Skills) != 1 {
			t.Fatalf("context not forwarded: %d %+v", rec.Code, service.gotCreate)
		}
	}
}

func TestExecutionSkillPackagePreflight(t *testing.T) {
	for _, authorized := range []bool{false, true} {
		h := NewExecutionHandler(&executionServiceFake{})
		h.contextResolver = func(_ *http.Request, user string) localconversation.InstructionResolver {
			return func(_ context.Context, kind, id string) (localconversation.InstructionSnapshot, error) {
				if user != "owner" || kind != "skill" || id != "skill" {
					t.Fatal("wrong authorization context")
				}
				if !authorized {
					return localconversation.InstructionSnapshot{}, errors.New("private")
				}
				return localconversation.InstructionSnapshot{Package: &protocol.SkillRef{SkillID: id, Source: "platform", Version: "1", Digest: strings.Repeat("a", 64), PackageObjectID: "object"}}, nil
			}
		}
		req := httptest.NewRequest("GET", "/api/execution/skills/skill/package", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
		req = pathvar.WithVars(req, map[string]string{"skill_id": "skill"})
		rec := httptest.NewRecorder()
		h.SkillPackage(rec, req)
		if authorized && (rec.Code != 200 || !strings.Contains(rec.Body.String(), `"available":true`) || strings.Contains(rec.Body.String(), "download_url")) {
			t.Fatalf("bad preflight %d %s", rec.Code, rec.Body)
		}
		if !authorized && rec.Code != 400 {
			t.Fatal("unauthorized selection accepted")
		}
	}
}

func TestExecutionImageOnlyFirstMessageContract(t *testing.T) {
	service := &executionServiceFake{}
	req := httptest.NewRequest("POST", "/api/execution/conversations", strings.NewReader(`{"initial_content":"","client_request_id":"00000000-0000-0000-0000-000000000031","images":[{"id":"`+strings.Repeat("a", 64)+`","gateway_id":"g","name":"a.png","mime_type":"image/png","size_bytes":100}]}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
	rec := httptest.NewRecorder()
	NewExecutionHandler(service).CreateConversation(rec, req)
	if rec.Code != 201 || len(service.gotCreate.RequestContext.Images) != 1 {
		t.Fatal(rec.Code, rec.Body)
	}
}

func TestCursorTextMaterialsCreateContract(t *testing.T) {
	for _, denied := range []bool{false, true} {
		service := &executionServiceFake{}
		h := NewExecutionHandler(service)
		h.materialsLoader = func(_ *http.Request, user, task, id string) ([]localconversation.Material, error) {
			if user != "owner" || task != "task" {
				t.Fatal("untrusted material scope", user, task)
			}
			if denied {
				return nil, errors.New("forbidden")
			}
			return []localconversation.Material{{ID: "task:task", Name: "Task", Content: "server-only-reference", Version: "v2"}}, nil
		}
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"client_request_id":"00000000-0000-0000-0000-000000000032","provider":"cursor","work_item_id":"task","initial_content":"summarize","permission_mode":"ask","material_ids":["task:task"],"prompt_snapshot":"forged"}`))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
		rec := httptest.NewRecorder()
		h.CreateConversation(rec, req)
		if denied {
			if rec.Code != 400 || service.gotUser != "" {
				t.Fatalf("unauthorized material accepted: %d", rec.Code)
			}
			continue
		}
		prepared := service.gotCreate.RequestContext
		if rec.Code != 201 || !strings.Contains(prepared.Prompt, "server-only-reference") || strings.Contains(prepared.Prompt, "forged") || !strings.Contains(string(prepared.Meta), "digest") {
			t.Fatalf("%d %+v", rec.Code, prepared)
		}
	}
}

func TestExecutionContextErrorReasons(t *testing.T) {
	for _, tc := range []struct {
		cause error
		code  string
	}{
		{localconversation.ErrContextForbidden, "resource_forbidden"},
		{localconversation.ErrContextInactive, "resource_inactive"},
		{localconversation.ErrSkillPackageMissing, "skill_package_missing"},
		{localconversation.ErrSkillPackageInvalid, "skill_package_invalid"},
		{localconversation.ErrSkillPackageRead, "skill_package_read_failed"},
	} {
		for _, agent := range []bool{false, true} {
			h := NewExecutionHandler(&executionServiceFake{})
			h.contextResolver = func(*http.Request, string) localconversation.InstructionResolver {
				return func(_ context.Context, kind, id string) (localconversation.InstructionSnapshot, error) {
					if kind == "agent" {
						return localconversation.InstructionSnapshot{ID: id, Content: "instruction", SkillIDs: []string{"skill"}}, nil
					}
					return localconversation.InstructionSnapshot{}, tc.cause
				}
			}
			req := httptest.NewRequest("GET", "/", nil)
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer"))
			rec := httptest.NewRecorder()
			if agent {
				req = pathvar.WithVars(req, map[string]string{"agent_id": "agent"})
				h.AgentContext(rec, req)
			} else {
				req = pathvar.WithVars(req, map[string]string{"skill_id": "skill"})
				h.SkillPackage(rec, req)
			}
			if !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatal(agent, tc.code, rec.Body)
			}
			if agent && !strings.Contains(rec.Body.String(), "Agent 关联的") {
				t.Fatal(rec.Body)
			}
		}
	}
}
