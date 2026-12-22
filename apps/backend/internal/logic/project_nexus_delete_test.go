package logic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestDeleteNexusWikiDoesNotDeleteWhenActiveBindingIDIsMissing(t *testing.T) {
	var wikiDeleteCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/wikis/wiki-1/context-bindings":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"bindingId":"","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"project-1","wikiId":"wiki-1","relation":"primary","status":"active","bindingRevision":"4"}]}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-1":
			wikiDeleteCalled = true
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":"wiki_context_bindings_active"}`))
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	logic := &LifecycleAPILogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{
			NexusClient: nexus.NewClient(nexus.Config{BaseURL: server.URL}),
		},
	}

	err := logic.deleteNexusWikiIfConfigured("project-1", "wiki-1")
	if err == nil || !strings.Contains(err.Error(), "bindingId is required") {
		t.Fatalf("deleteNexusWikiIfConfigured error = %v, want missing binding ID error", err)
	}
	if wikiDeleteCalled {
		t.Fatal("DeleteWiki was called even though the active binding had no ID to disable")
	}
}

func TestDeleteNexusWikiReadsWrappedBindingResponses(t *testing.T) {
	var bindingDisabled bool
	var wikiDeleteCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/wikis/wiki-1/context-bindings":
			if r.URL.Query().Get("objectId") != "" {
				t.Fatalf("objectId query = %q, want no objectId filter", r.URL.Query().Get("objectId"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"items":[{"bindingId":"binding-1","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"project-1","wikiId":"wiki-1","relation":"primary","status":"active","bindingRevision":"4"}]}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-1/context-bindings/binding-1":
			var body nexus.DisableProjectWikiBindingRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode binding disable request: %v", err)
			}
			if body.WorkspaceID != "workspace-1" || body.ExpectedBindingRevision != "4" || body.Reason == "" {
				t.Fatalf("unexpected binding disable request: %#v", body)
			}
			bindingDisabled = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"binding":{"bindingId":"binding-1","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"project-1","wikiId":"wiki-1","relation":"primary","status":"disabled","bindingRevision":"5"}}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-1":
			wikiDeleteCalled = true
			if !bindingDisabled {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"code":"wiki_context_bindings_active","bindingIds":["binding-1"]}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	logic := &LifecycleAPILogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{
			NexusClient: nexus.NewClient(nexus.Config{BaseURL: server.URL}),
		},
	}

	if err := logic.deleteNexusWikiIfConfigured("project-1", "wiki-1"); err != nil {
		t.Fatalf("deleteNexusWikiIfConfigured returned error: %v", err)
	}
	if !bindingDisabled {
		t.Fatal("active binding was not disabled before Wiki deletion")
	}
	if !wikiDeleteCalled {
		t.Fatal("DeleteWiki was not called after binding disablement")
	}
}

func TestDeleteNexusWikiFindsBindingWhenNexusProjectIDDiffers(t *testing.T) {
	var bindingDisabled bool
	var wikiDeleteCalled bool
	var requestedObjectID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/wikis/wiki-1/context-bindings":
			requestedObjectID = r.URL.Query().Get("objectId")
			w.Header().Set("Content-Type", "application/json")
			if requestedObjectID != "" {
				_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"items":[]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"items":[{"bindingId":"binding-1","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"nexus-project-1","wikiId":"wiki-1","relation":"primary","status":"active","bindingRevision":"4"}]}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-1/context-bindings/binding-1":
			var body nexus.DisableProjectWikiBindingRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode binding disable request: %v", err)
			}
			if body.WorkspaceID != "workspace-1" || body.ExpectedBindingRevision != "4" {
				t.Fatalf("unexpected binding disable request: %#v", body)
			}
			bindingDisabled = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"binding":{"bindingId":"binding-1","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"nexus-project-1","wikiId":"wiki-1","relation":"primary","status":"disabled","bindingRevision":"5"}}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-1":
			wikiDeleteCalled = true
			if !bindingDisabled {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"code":"wiki_context_bindings_active","bindingIds":["binding-1"]}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	logic := &LifecycleAPILogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{
			NexusClient: nexus.NewClient(nexus.Config{BaseURL: server.URL}),
		},
	}

	if err := logic.deleteNexusWikiIfConfigured("codriver-project-1", "wiki-1"); err != nil {
		t.Fatalf("deleteNexusWikiIfConfigured returned error: %v", err)
	}
	if requestedObjectID != "" {
		t.Fatalf("binding query objectId = %q, want no Codriver ID filter", requestedObjectID)
	}
	if !bindingDisabled {
		t.Fatal("active Nexus Project binding was not disabled")
	}
	if !wikiDeleteCalled {
		t.Fatal("DeleteWiki was not called after binding disablement")
	}
}
