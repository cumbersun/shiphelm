package nexus_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/nexus"
)

func TestClient_ListWikisAcceptsNexusResponseShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.EscapedPath() != "/api/v1/wikis" {
			t.Fatalf("path = %s, want /api/v1/wikis", r.URL.EscapedPath())
		}
		if r.Header.Get("x-api-key") != "api-key" || r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("missing auth headers")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"wikis": [{
				"wikiId": "wiki-1",
				"displayName": "Engineering",
				"classification": {
					"displayName": "Shared"
				}
			}]
		}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.ListWikis(context.Background(), "")
	if err != nil {
		t.Fatalf("ListWikis returned error: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("items len = %d, want 1: %#v", len(resp.Items), resp.Items)
	}
	if resp.Items[0].ID != "wiki-1" || resp.Items[0].Name != "Engineering" || resp.Items[0].Description != "Shared" {
		t.Fatalf("unexpected wiki: %#v", resp.Items[0])
	}
}

func TestClient_ListWikisSendsTypeFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.EscapedPath() != "/api/v1/wikis" {
			t.Fatalf("path = %s, want /api/v1/wikis", r.URL.EscapedPath())
		}
		if r.URL.Query().Get("type") != "business" {
			t.Fatalf("type query = %q, want business", r.URL.Query().Get("type"))
		}
		_, _ = w.Write([]byte(`{"wikis":[]}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	if _, err := c.ListWikis(context.Background(), " business "); err != nil {
		t.Fatalf("ListWikis returned error: %v", err)
	}
}

func TestClient_UsesConfiguredAPIPrefix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v1/wikis" {
			t.Fatalf("path = %s, want /v1/wikis", r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{"wikis":[]}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token", APIPrefix: "/v1"})
	if _, err := c.ListWikis(context.Background(), ""); err != nil {
		t.Fatalf("ListWikis returned error: %v", err)
	}
}

func TestClient_ReadDocumentEscapesDocumentPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/documents/domain/%E8%AE%A2%E5%8D%95.md" {
			t.Fatalf("path = %s", r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{"title":"订单","path":"domain/订单.md","markdown":"# 订单"}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	doc, err := c.ReadDocument(context.Background(), "wiki-1", "domain/订单.md")
	if err != nil {
		t.Fatalf("ReadDocument returned error: %v", err)
	}
	if doc.Title != "订单" || doc.ContentRaw != "# 订单" {
		t.Fatalf("unexpected document: %#v", doc)
	}
}

func TestClient_ListDocumentsReadsDocumentList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/documents" {
			t.Fatalf("path = %s", r.URL.EscapedPath())
		}
		if r.URL.Query().Get("prefix") != "domain" || r.URL.Query().Get("limit") != "100" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		if r.Header.Get("x-api-key") != "api-key" || r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("missing auth headers")
		}
		_, _ = w.Write([]byte(`{"documents":[{"title":"订单首页","docPath":"domain/index.md","summary":"首页"}]}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.ListDocuments(context.Background(), "wiki-1", "domain", 100)
	if err != nil {
		t.Fatalf("ListDocuments returned error: %v", err)
	}
	if len(resp.Items) != 1 || resp.Items[0].Path != "domain/index.md" || resp.Items[0].Title != "订单首页" {
		t.Fatalf("unexpected documents: %#v", resp)
	}
}

func TestClient_ListDocumentsAcceptsNestedPathList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"paths":["domain/index.md","tech/design.md"]}}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.ListDocuments(context.Background(), "wiki-1", "", 0)
	if err != nil {
		t.Fatalf("ListDocuments returned error: %v", err)
	}
	if len(resp.Items) != 2 || resp.Items[0].Title != "index.md" || resp.Items[1].Path != "tech/design.md" {
		t.Fatalf("unexpected documents: %#v", resp.Items)
	}
}

func TestClient_CreateWikiAndUploadMaterials(t *testing.T) {
	var sawCreate bool
	var sawUpload bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/api/v1/wikis":
			sawCreate = true
			var body nexus.CreateWikiRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode create body: %v", err)
			}
			if body.DisplayName != "CRM 知识库" || body.Classification != "Business" {
				t.Fatalf("unexpected create body: %#v", body)
			}
			_, _ = w.Write([]byte(`{"wikiId":"wiki-new","displayName":"CRM 知识库"}`))
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/api/v1/wikis/wiki-new/materials":
			sawUpload = true
			var body nexus.UploadMaterialsRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode upload body: %v", err)
			}
			if len(body.Items) != 1 || body.Items[0].Slug != "crm-a" {
				t.Fatalf("unexpected upload body: %#v", body)
			}
			_, _ = w.Write([]byte(`{"wikiId":"wiki-new","total":1,"succeeded":1,"failed":0,"items":[{"index":0,"status":"succeeded","result":{"materialId":"mat_1"}}]}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	created, err := c.CreateWiki(context.Background(), nexus.CreateWikiRequest{DisplayName: "CRM 知识库", Classification: "Business"})
	if err != nil {
		t.Fatalf("CreateWiki returned error: %v", err)
	}
	if created.ID != "wiki-new" {
		t.Fatalf("created id = %q", created.ID)
	}
	uploaded, err := c.UploadMaterials(context.Background(), "wiki-new", nexus.UploadMaterialsRequest{Items: []nexus.MaterialItem{{URL: "https://example.com/a", Slug: "crm-a"}}})
	if err != nil {
		t.Fatalf("UploadMaterials returned error: %v", err)
	}
	if uploaded.Succeeded != 1 || uploaded.Items[0].Status != "succeeded" {
		t.Fatalf("unexpected upload response: %#v", uploaded)
	}
	if !sawCreate || !sawUpload {
		t.Fatalf("missing expected requests create=%v upload=%v", sawCreate, sawUpload)
	}
}

func TestClient_CreateWikiReadsWrappedDataResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/api/v1/wikis" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"wikiId":"wiki-wrapped","displayName":"CRM 知识库","classification":"Business"}}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	created, err := c.CreateWiki(context.Background(), nexus.CreateWikiRequest{DisplayName: "CRM 知识库", Classification: "Business"})
	if err != nil {
		t.Fatalf("CreateWiki returned error: %v", err)
	}
	if created.ID != "wiki-wrapped" || created.WikiID != "wiki-wrapped" {
		t.Fatalf("created wiki id not decoded from wrapped response: %#v", created)
	}
	if created.DisplayName != "CRM 知识库" || created.Classification != "Business" {
		t.Fatalf("created metadata not decoded from wrapped response: %#v", created)
	}
}

func TestClient_DeleteWiki(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.EscapedPath() != "/api/v1/wikis/wiki-1" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	if err := c.DeleteWiki(context.Background(), "wiki-1"); err != nil {
		t.Fatalf("DeleteWiki returned error: %v", err)
	}
}

func TestClient_ListProjectWikiBindingsUsesExternalV1Path(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/context-bindings" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		if r.URL.Query().Get("wikiId") != "" || r.URL.Query().Get("workspaceId") != "workspace-1" || r.URL.Query().Get("objectType") != "Project" || r.URL.Query().Get("objectId") != "project-1" || r.URL.Query().Get("relation") != "primary" || r.URL.Query().Get("status") != "active" {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		if r.Header.Get("x-api-key") != "api-key" || r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("missing auth headers")
		}
		_, _ = w.Write([]byte(`{"items":[{"bindingId":"binding-1","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"project-1","wikiId":"wiki-1","relation":"primary","status":"active","bindingRevision":"4"}]}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.ListProjectWikiBindings(context.Background(), "wiki-1", "workspace-1", "project-1")
	if err != nil {
		t.Fatalf("ListProjectWikiBindings returned error: %v", err)
	}
	if len(resp.Items) != 1 || resp.Items[0].BindingID != "binding-1" || resp.Items[0].BindingRevision != "4" {
		t.Fatalf("unexpected bindings: %#v", resp.Items)
	}
}

func TestClient_DisableProjectWikiBindingUsesExternalV1Path(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/context-bindings/binding-1" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		var body nexus.DisableProjectWikiBindingRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.WorkspaceID != "workspace-1" || body.ExpectedBindingRevision != "4" || body.Reason != "delete project" {
			t.Fatalf("unexpected body: %#v", body)
		}
		_, _ = w.Write([]byte(`{"binding":{"bindingId":"binding-1","workspaceId":"workspace-1","sourceObjectType":"Project","sourceObjectId":"project-1","wikiId":"wiki-1","relation":"primary","status":"disabled","bindingRevision":"5"}}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.DisableProjectWikiBinding(context.Background(), "wiki-1", "binding-1", nexus.DisableProjectWikiBindingRequest{WorkspaceID: "workspace-1", ExpectedBindingRevision: "4", Reason: "delete project"})
	if err != nil {
		t.Fatalf("DisableProjectWikiBinding returned error: %v", err)
	}
	if resp.Binding.Status != "disabled" || resp.Binding.BindingRevision != "5" {
		t.Fatalf("unexpected binding response: %#v", resp.Binding)
	}
}

func TestClient_HTTPErrorIncludesRequestAndBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"classification not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	_, err := c.CreateWiki(context.Background(), nexus.CreateWikiRequest{DisplayName: "CRM 知识库", Classification: "Business"})
	if err == nil {
		t.Fatalf("CreateWiki returned nil error")
	}
	var nexusErr *nexus.Error
	if !errors.As(err, &nexusErr) {
		t.Fatalf("error type = %T, want *nexus.Error", err)
	}
	if nexusErr.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", nexusErr.StatusCode)
	}
	msg := err.Error()
	if !strings.Contains(msg, "nexus POST /api/v1/wikis returned status 404") || !strings.Contains(msg, "classification not found") {
		t.Fatalf("error message missing request or body: %q", msg)
	}
}

func TestClient_UploadMaterialFilesUsesMultipart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			t.Fatalf("content-type = %q", r.Header.Get("Content-Type"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		if r.FormValue("items") != `[{"slug":"prd"}]` {
			t.Fatalf("items = %q", r.FormValue("items"))
		}
		files := r.MultipartForm.File["files"]
		if len(files) != 1 || files[0].Filename != "prd.md" {
			t.Fatalf("files = %#v", files)
		}
		f, err := files[0].Open()
		if err != nil {
			t.Fatalf("open uploaded file: %v", err)
		}
		defer f.Close()
		raw, _ := io.ReadAll(f)
		if string(raw) != "# PRD" {
			t.Fatalf("file content = %q", raw)
		}
		_, _ = w.Write([]byte(`{"wikiId":"wiki-1","total":1,"succeeded":1,"failed":0}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.UploadMaterialFiles(context.Background(), "wiki-1", []nexus.FilePart{{FileName: "prd.md", Reader: bytes.NewBufferString("# PRD")}}, `[{"slug":"prd"}]`)
	if err != nil {
		t.Fatalf("UploadMaterialFiles returned error: %v", err)
	}
	if resp.Total != 1 || resp.Succeeded != 1 {
		t.Fatalf("unexpected response: %#v", resp)
	}
}

func TestClient_ImportMaterialFilesPostsMultipartImportJob(t *testing.T) {
	var sawImport bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/v1/integration/material-import-jobs":
			sawImport = true
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				t.Fatalf("content-type = %q", r.Header.Get("Content-Type"))
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("ParseMultipartForm: %v", err)
			}
			if r.FormValue("workspaceId") != "workspace-1" ||
				r.FormValue("title") != "Draft" ||
				r.FormValue("sourceType") != "file" ||
				r.FormValue("idempotencyKey") != "draft-1" ||
				r.FormValue("scanStatus") != "clean" {
				t.Fatalf("unexpected form values: %#v", r.MultipartForm.Value)
			}
			if r.FormValue("confirmation[confirmed]") != "true" {
				t.Fatalf("confirmation[confirmed] = %q", r.FormValue("confirmation[confirmed]"))
			}
			if r.FormValue("context[intent]") != "adopt" || r.FormValue("context[replaceExisting]") != "true" {
				t.Fatalf("unexpected context values: %#v", r.MultipartForm.Value)
			}
			var links []nexus.MaterialImportLink
			if err := json.Unmarshal([]byte(r.FormValue("links")), &links); err != nil {
				t.Fatalf("links json: %v", err)
			}
			if len(links) != 1 || links[0].ConnectionID != "conn-1" || links[0].ObjectType != "Ticket" || links[0].ExternalID != "wi-1" {
				t.Fatalf("unexpected links: %#v", links)
			}
			files := r.MultipartForm.File["files"]
			if len(files) != 1 || files[0].Filename != "draft.md" {
				t.Fatalf("files = %#v", files)
			}
			f, err := files[0].Open()
			if err != nil {
				t.Fatalf("open uploaded file: %v", err)
			}
			defer f.Close()
			raw, _ := io.ReadAll(f)
			if string(raw) != "# PRD" {
				t.Fatalf("file content = %q", raw)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"job":{"id":"job-1","workspaceId":"workspace-1","status":"queued","materialId":"mat-1","parseStatus":null,"indexStatus":null,"stages":{},"error":null,"submittedAt":"2026-01-01T00:00:00Z","startedAt":null,"completedAt":null},"materialId":"mat-1"}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token", APIPrefix: "/v1", WorkspaceID: "workspace-1"})
	resp, err := c.ImportMaterialFiles(context.Background(), nexus.CreateMaterialImportJobRequest{
		Title:          "Draft",
		IdempotencyKey: "draft-1",
		Links: []nexus.MaterialImportLink{{
			ConnectionID: "conn-1",
			ObjectType:   "Ticket",
			ExternalID:   "wi-1",
			Relation:     "evidence",
		}},
		Context:      nexus.MaterialImportContext{Intent: "adopt", ReplaceExisting: true},
		Confirmation: map[string]any{"confirmed": true},
	}, []nexus.FilePart{{FileName: "draft.md", ContentType: "text/markdown", Reader: strings.NewReader("# PRD")}})
	if err != nil {
		t.Fatalf("ImportMaterialFiles returned error: %v", err)
	}
	if resp.Succeeded != 1 || resp.Items[0].Result["materialId"] != "mat-1" {
		t.Fatalf("unexpected import response: %#v", resp)
	}
	if !sawImport {
		t.Fatalf("missing material import job call")
	}
}

func TestClient_ImportMaterialFilesWithSpaceIDUsesCodriveProviderEndpoint(t *testing.T) {
	var sawImport bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/v1/integration/providers/Codrive/material-import-jobs" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		sawImport = true
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		if r.FormValue("spaceId") != "space-1" || r.FormValue("workspaceId") != "" {
			t.Fatalf("unexpected workspace fields: %#v", r.MultipartForm.Value)
		}
		var links []nexus.MaterialImportLink
		if err := json.Unmarshal([]byte(r.FormValue("links")), &links); err != nil {
			t.Fatalf("links json: %v", err)
		}
		if len(links) != 1 || links[0].Provider != "Codrive" || links[0].ConnectionID != "" || links[0].ExternalID != "wi-1" {
			t.Fatalf("unexpected links: %#v", links)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"job":{"id":"job-1","workspaceId":"resolved-ws","status":"queued","materialId":"mat-1","parseStatus":null,"indexStatus":null,"stages":{},"error":null,"submittedAt":"2026-01-01T00:00:00Z","startedAt":null,"completedAt":null},"materialId":"mat-1"}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token", APIPrefix: "/v1"})
	resp, err := c.ImportMaterialFiles(context.Background(), nexus.CreateMaterialImportJobRequest{
		SpaceID:        "space-1",
		Title:          "Draft",
		IdempotencyKey: "draft-1",
		Links: []nexus.MaterialImportLink{{
			Provider:   "Codrive",
			ObjectType: "Ticket",
			ExternalID: "wi-1",
			Relation:   "evidence",
		}},
		Confirmation: map[string]any{"confirmed": true},
	}, []nexus.FilePart{{FileName: "draft.md", ContentType: "text/markdown", Reader: strings.NewReader("# PRD")}})
	if err != nil {
		t.Fatalf("ImportMaterialFiles returned error: %v", err)
	}
	if resp.Succeeded != 1 || !sawImport {
		t.Fatalf("unexpected import result: %#v saw=%v", resp, sawImport)
	}
}

func TestClient_ImportMaterialFilesWithSpaceIDIgnoresConfiguredWorkspaceID(t *testing.T) {
	var sawImport bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/v1/integration/providers/Codrive/material-import-jobs" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		sawImport = true
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		if r.FormValue("spaceId") != "space-1" || r.FormValue("workspaceId") != "" {
			t.Fatalf("unexpected workspace fields: %#v", r.MultipartForm.Value)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"job":{"id":"job-1","workspaceId":"resolved-ws","status":"queued","materialId":"mat-1","parseStatus":null,"indexStatus":null,"stages":{},"error":null,"submittedAt":"2026-01-01T00:00:00Z","startedAt":null,"completedAt":null},"materialId":"mat-1"}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token", APIPrefix: "/v1", WorkspaceID: "configured-ws"})
	resp, err := c.ImportMaterialFiles(context.Background(), nexus.CreateMaterialImportJobRequest{
		SpaceID:        "space-1",
		Title:          "Draft",
		IdempotencyKey: "draft-1",
		Confirmation:   map[string]any{"confirmed": true},
	}, []nexus.FilePart{{FileName: "draft.md", ContentType: "text/markdown", Reader: strings.NewReader("# PRD")}})
	if err != nil {
		t.Fatalf("ImportMaterialFiles returned error: %v", err)
	}
	if resp.WikiID != "resolved-ws" || resp.Succeeded != 1 || !sawImport {
		t.Fatalf("unexpected import result: %#v saw=%v", resp, sawImport)
	}
}

func TestClient_ImportMaterialWithSourceURLUsesProviderEndpoint(t *testing.T) {
	var sawImport bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/v1/integration/providers/Codrive/material-import-jobs" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
		}
		sawImport = true
		var payload nexus.CreateMaterialImportJobRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if payload.SpaceID != "space-1" || payload.WorkspaceID != "" {
			t.Fatalf("unexpected workspace fields: %#v", payload)
		}
		if payload.Title != "bug.png" || payload.SourceType != "url" || payload.SourceURL != "https://cdn.example.com/bug.png" {
			t.Fatalf("unexpected source fields: %#v", payload)
		}
		if len(payload.Links) != 1 || payload.Links[0].Provider != "Codrive" || payload.Links[0].ObjectType != "Ticket" || payload.Links[0].ExternalID != "wi-1" {
			t.Fatalf("unexpected links: %#v", payload.Links)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"job":{"id":"job-1","workspaceId":"resolved-ws","status":"queued","materialId":"mat-1","parseStatus":null,"indexStatus":null,"stages":{},"error":null,"submittedAt":"2026-01-01T00:00:00Z","startedAt":null,"completedAt":null},"materialId":"mat-1"}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token", APIPrefix: "/v1"})
	resp, err := c.ImportMaterial(context.Background(), nexus.CreateMaterialImportJobRequest{
		SpaceID:        "space-1",
		Title:          "bug.png",
		SourceType:     "url",
		SourceURL:      "https://cdn.example.com/bug.png",
		IdempotencyKey: "attachment-1",
		Links: []nexus.MaterialImportLink{{
			Provider:   "Codrive",
			ObjectType: "Ticket",
			ExternalID: "wi-1",
			Relation:   "evidence",
		}},
		Confirmation: map[string]any{"confirmed": true},
	})
	if err != nil {
		t.Fatalf("ImportMaterial returned error: %v", err)
	}
	if resp.Succeeded != 1 || resp.WikiID != "resolved-ws" || !sawImport {
		t.Fatalf("unexpected import result: %#v saw=%v", resp, sawImport)
	}
}

func TestClient_SearchUsers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/v1/users" {
			t.Fatalf("path = %s", r.URL.EscapedPath())
		}
		if r.URL.Query().Get("q") != "alice" || r.URL.Query().Get("limit") != "20" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"users":[{"userId":"u1","username":"Alice","email":"alice@example.com"}]}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.SearchUsers(context.Background(), "alice", 20)
	if err != nil {
		t.Fatalf("SearchUsers returned error: %v", err)
	}
	if len(resp.Items) != 1 || resp.Items[0].Identity != "alice@example.com" {
		t.Fatalf("unexpected users: %#v", resp.Items)
	}
}

func TestClient_ListWikiUsers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/users" {
			t.Fatalf("path = %s, want /api/v1/wikis/wiki-1/users", r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{
			"wikiId":"wiki-1",
			"users":[{
				"identity":"alice@example.com",
				"email":"alice@example.com",
				"displayName":"Alice",
				"avatarUrl":"https://example.com/avatar.png",
				"status":"Active",
				"permission":"Write",
				"grantedAt":"2026-06-04T10:00:00Z"
			}]
		}`))
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	resp, err := c.ListWikiUsers(context.Background(), "wiki-1")
	if err != nil {
		t.Fatalf("ListWikiUsers returned error: %v", err)
	}
	if resp.WikiID != "wiki-1" || len(resp.Users) != 1 {
		t.Fatalf("unexpected response: %#v", resp)
	}
	user := resp.Users[0]
	if user.Identity != "alice@example.com" || user.DisplayName != "Alice" || user.Permission != "Write" || user.GrantedAt != "2026-06-04T10:00:00Z" {
		t.Fatalf("unexpected user: %#v", user)
	}
}

func TestClient_GrantWikiUserPermissionSetsAuthHeadersAndBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/permissions/users" {
			t.Fatalf("path = %s, want /api/v1/wikis/wiki-1/permissions/users", r.URL.EscapedPath())
		}
		if r.Header.Get("x-api-key") != "api-key" {
			t.Fatalf("x-api-key = %q, want api-key", r.Header.Get("x-api-key"))
		}
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("Authorization = %q, want Bearer token", r.Header.Get("Authorization"))
		}

		var body nexus.GrantWikiUserPermissionRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		if body.Identity != "wallace-wbe@gate.me" || body.Permission != "Read" {
			t.Fatalf("unexpected request body: %#v", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	if err := c.GrantWikiUserPermission(context.Background(), "wiki-1", nexus.GrantWikiUserPermissionRequest{
		Identity:   "wallace-wbe@gate.me",
		Permission: "Read",
	}); err != nil {
		t.Fatalf("GrantWikiUserPermission returned error: %v", err)
	}
}

func TestClient_GrantWikiUserPermissionsDeduplicatesInSingleRequest(t *testing.T) {
	var requestBody nexus.GrantWikiUserPermissionsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/api/v1/wikis/wiki-1/permissions/users" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.EscapedPath())
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	users := []nexus.GrantWikiUserPermissionRequest{{Identity: "user-001@example.com", Permission: "Write"}, {Identity: " USER-001@example.com ", Permission: "Write"}, {Identity: "user-002@example.com", Permission: "Write"}}
	c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
	if err := c.GrantWikiUserPermissions(context.Background(), "wiki-1", nexus.GrantWikiUserPermissionsRequest{Users: users}); err != nil {
		t.Fatalf("GrantWikiUserPermissions returned error: %v", err)
	}
	if len(requestBody.Users) != 2 {
		t.Fatalf("user count = %d, want 2", len(requestBody.Users))
	}
	if requestBody.Users[0].Identity != "user-001@example.com" || requestBody.Users[1].Identity != "user-002@example.com" {
		t.Fatalf("unexpected users: %#v", requestBody.Users)
	}
}

func TestClient_MapsHTTPErrorCodes(t *testing.T) {
	cases := []struct {
		name string
		code int
		want string
	}{
		{name: "unauthorized", code: http.StatusUnauthorized, want: "nexus_unauthorized"},
		{name: "forbidden", code: http.StatusForbidden, want: "nexus_forbidden"},
		{name: "not found", code: http.StatusNotFound, want: "nexus_not_found"},
		{name: "conflict", code: http.StatusConflict, want: "nexus_conflict"},
		{name: "server error", code: http.StatusBadGateway, want: "nexus_unavailable"},
		{name: "default", code: http.StatusBadRequest, want: "nexus_error"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "upstream failed", tc.code)
			}))
			defer srv.Close()

			c := nexus.NewClient(nexus.Config{BaseURL: srv.URL, APIKey: "api-key", APIToken: "token"})
			_, err := c.ListWikis(context.Background(), "")
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			var nexusErr *nexus.Error
			if !errors.As(err, &nexusErr) {
				t.Fatalf("error type = %T, want *nexus.Error", err)
			}
			if nexusErr.Code != tc.want {
				t.Fatalf("code = %q, want %q", nexusErr.Code, tc.want)
			}
			if nexusErr.StatusCode != tc.code {
				t.Fatalf("status code = %d, want %d", nexusErr.StatusCode, tc.code)
			}
		})
	}
}
