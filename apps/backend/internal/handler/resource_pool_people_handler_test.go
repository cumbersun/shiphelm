package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

const resourcePoolAuthorizationTestUserID = "a25c8ac2-ddc7-4146-805a-af5e4f5525e2"

type resourcePoolAuthorizationUsersStub struct {
	model.UsersModel
}

func (resourcePoolAuthorizationUsersStub) FindOne(context.Context, string) (*model.Users, error) {
	return &model.Users{Id: resourcePoolAuthorizationTestUserID}, nil
}

type resourcePoolAuthorizationRolesStub struct {
	model.RoleAssignmentsModel
	isSystemAdmin bool
}

func (stub resourcePoolAuthorizationRolesStub) IsSystemAdmin(context.Context, string) (bool, error) {
	return stub.isSystemAdmin, nil
}

func TestResourcePoolAuthorizedAllowsSystemAdmin(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/resource-pool/people", nil)
	ctx := context.WithValue(request.Context(), ctxkey.UserIDKey, resourcePoolAuthorizationTestUserID)
	request = request.WithContext(ctx)

	svcCtx := &svc.ServiceContext{
		ModelStores:          svc.ModelStores{UsersModel: resourcePoolAuthorizationUsersStub{}},
		RoleAssignmentsModel: resourcePoolAuthorizationRolesStub{isSystemAdmin: true},
	}

	if !resourcePoolAuthorized(request, svcCtx) {
		t.Fatal("expected system administrator to access the resource pool")
	}
}

func TestResourcePoolAuthorizedDeniesNonSystemAdminWithoutHrPmoRole(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/resource-pool/people", nil)
	ctx := context.WithValue(request.Context(), ctxkey.UserIDKey, resourcePoolAuthorizationTestUserID)
	request = request.WithContext(ctx)

	svcCtx := &svc.ServiceContext{
		ModelStores:          svc.ModelStores{UsersModel: resourcePoolAuthorizationUsersStub{}},
		RoleAssignmentsModel: resourcePoolAuthorizationRolesStub{isSystemAdmin: false},
	}

	if resourcePoolAuthorized(request, svcCtx) {
		t.Fatal("expected non-system administrator without an HR or PMO role to be denied")
	}
}

func TestResourcePoolPersonPatchRequestDecodesMultipleModuleIDs(t *testing.T) {
	var request resourcePoolPersonPatchRequest
	if err := json.NewDecoder(strings.NewReader(`{"moduleIds":["module-a","module-b"],"version":3}`)).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if request.ModuleIDs == nil || len(*request.ModuleIDs) != 2 || (*request.ModuleIDs)[0] != "module-a" || (*request.ModuleIDs)[1] != "module-b" {
		t.Fatalf("ModuleIDs = %#v, want [module-a module-b]", request.ModuleIDs)
	}
}

func TestResourcePoolPersonPatchRequestDecodesOwnerBusinessIDs(t *testing.T) {
	ownerBusinessID := "28bc4fe0-bf2b-483a-be57-b9b039219395"
	var request resourcePoolPersonPatchRequest
	if err := json.NewDecoder(strings.NewReader(`{"ownerBusinessIds":["` + ownerBusinessID + `"],"version":3}`)).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if request.OwnerBusinessIDs == nil || len(*request.OwnerBusinessIDs) != 1 || (*request.OwnerBusinessIDs)[0] != ownerBusinessID {
		t.Fatalf("OwnerBusinessIDs = %#v, want [%s]", request.OwnerBusinessIDs, ownerBusinessID)
	}
}

type resourcePoolPeopleEditorRepoStub struct {
	patch repo.ResourcePoolPeopleEditorPatch
}

func (stub *resourcePoolPeopleEditorRepoStub) UpdatePerson(_ context.Context, _ uuid.UUID, _ int64, patch repo.ResourcePoolPeopleEditorPatch) (repo.ResourcePoolProfile, error) {
	stub.patch = patch
	return repo.ResourcePoolProfile{IsOwner: len(patch.OwnerBusinessIDs) > 0, Version: 2}, nil
}

func TestResourcePoolPersonPatchPassesOwnerBusinessIDsToEditor(t *testing.T) {
	userID, _ := uuid.Parse(resourcePoolAuthorizationTestUserID)
	personID := uuid.New()
	ownerBusinessID := uuid.New()
	editor := &resourcePoolPeopleEditorRepoStub{}
	svcCtx := &svc.ServiceContext{
		ModelStores:                  svc.ModelStores{UsersModel: resourcePoolAuthorizationUsersStub{}},
		RoleAssignmentsModel:         resourcePoolAuthorizationRolesStub{isSystemAdmin: true},
		ResourcePoolPeopleEditorRepo: editor,
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/resource-pool/people/"+personID.String(), bytes.NewBufferString(`{"ownerBusinessIds":["`+ownerBusinessID.String()+`"],"version":1}`))
	request = pathvar.WithVars(request, map[string]string{"userId": personID.String()})
	request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, resourcePoolAuthorizationTestUserID))
	response := httptest.NewRecorder()

	ResourcePoolPersonPatchHandler(svcCtx).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want 200", response.Code, response.Body.String())
	}
	if !editor.patch.OwnerBusinessIDsSet || len(editor.patch.OwnerBusinessIDs) != 1 || editor.patch.OwnerBusinessIDs[0] != ownerBusinessID {
		t.Fatalf("editor owner patch = %#v, want selected business %s", editor.patch, ownerBusinessID)
	}
	if editor.patch.UpdatedBy == nil || *editor.patch.UpdatedBy != userID {
		t.Fatalf("editor UpdatedBy = %v, want authenticated user %s", editor.patch.UpdatedBy, userID)
	}
}

func TestResourcePoolPersonPatchDistinguishesNullRoleOverrideFromOmitted(t *testing.T) {
	for _, test := range []struct {
		name           string
		body           string
		wantRoleSet    bool
		wantRoleKeyNil bool
	}{
		{name: "explicit null clears role", body: `{"roleOverride":null,"version":1}`, wantRoleSet: true, wantRoleKeyNil: true},
		{name: "omitted role leaves role unchanged", body: `{"version":1}`, wantRoleSet: false, wantRoleKeyNil: true},
		{name: "APPQC is accepted", body: `{"roleOverride":" appqc ","version":1}`, wantRoleSet: true, wantRoleKeyNil: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			personID := uuid.New()
			editor := &resourcePoolPeopleEditorRepoStub{}
			svcCtx := &svc.ServiceContext{
				ModelStores:                  svc.ModelStores{UsersModel: resourcePoolAuthorizationUsersStub{}},
				RoleAssignmentsModel:         resourcePoolAuthorizationRolesStub{isSystemAdmin: true},
				ResourcePoolPeopleEditorRepo: editor,
			}
			request := httptest.NewRequest(http.MethodPatch, "/api/resource-pool/people/"+personID.String(), bytes.NewBufferString(test.body))
			request = pathvar.WithVars(request, map[string]string{"userId": personID.String()})
			request = request.WithContext(context.WithValue(request.Context(), ctxkey.UserIDKey, resourcePoolAuthorizationTestUserID))
			response := httptest.NewRecorder()

			ResourcePoolPersonPatchHandler(svcCtx).ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s, want 200", response.Code, response.Body.String())
			}
			if editor.patch.RoleSet != test.wantRoleSet {
				t.Errorf("editor RoleSet = %t, want %t", editor.patch.RoleSet, test.wantRoleSet)
			}
			if test.name == "APPQC is accepted" && (editor.patch.RoleKey == nil || *editor.patch.RoleKey != "APPQC") {
				t.Errorf("APPQC canonical role = %v", editor.patch.RoleKey)
			}
			if (editor.patch.RoleKey == nil) != test.wantRoleKeyNil {
				t.Errorf("editor RoleKey = %v, want nil: %t", editor.patch.RoleKey, test.wantRoleKeyNil)
			}
		})
	}
}

func TestResourcePoolPersonPatchRequestKeepsLegacyModuleID(t *testing.T) {
	var request resourcePoolPersonPatchRequest
	if err := json.NewDecoder(strings.NewReader(`{"moduleId":"module-a","version":3}`)).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if string(request.ModuleID) != `"module-a"` {
		t.Fatalf("ModuleID = %s, want module-a", request.ModuleID)
	}
}

func TestResourcePoolPersonPatchRequestKeepsExplicitNullLegacyModuleID(t *testing.T) {
	var request resourcePoolPersonPatchRequest
	if err := json.NewDecoder(strings.NewReader(`{"moduleId":null,"version":3}`)).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if string(request.ModuleID) != "null" {
		t.Fatalf("ModuleID = %s, want explicit null", request.ModuleID)
	}
}
