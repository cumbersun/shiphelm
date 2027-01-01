package logic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestCreateBusinessWithConfiguredNexusBindsWiki(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/wikis" {
			t.Errorf("unexpected Nexus request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"wikiId":"wiki-1","displayName":"Payments"}`)
	}))
	defer server.Close()

	mappings := &businessWikiMappingRecorder{}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	})
	logic := NewLifecycleAPILogic(ctx, &svc.ServiceContext{
		BusinessRepo: &businessWebhookRepository{current: repo.BusinessRecord{
			ID: "business-1", SpaceID: "space-1", Name: "Payments",
		}},
		KnowledgeMappingRepo: mappings,
		NexusClient:          nexus.NewClient(nexus.Config{BaseURL: server.URL}),
	})
	created, err := logic.CreateBusiness(&types.CreateLifecycleBusinessRequest{SpaceID: "space-1", Name: "Payments"})
	if err != nil {
		t.Fatal(err)
	}
	if created.WikiID != "wiki-1" || mappings.wikiID != created.WikiID ||
		len(mappings.businessIDs) != 1 || mappings.businessIDs[0] != created.ID {
		t.Fatalf("unexpected Wiki binding: response=%#v wikiID=%q businessIDs=%v", created, mappings.wikiID, mappings.businessIDs)
	}
}

type businessWikiMappingRecorder struct {
	fakeAPIKnowledgeMappingRepo
	wikiID      string
	businessIDs []string
}

func (r *businessWikiMappingRecorder) UpsertStandaloneWikiVisibility(_ context.Context, wikiID string, businessIDs []string) error {
	r.wikiID = wikiID
	r.businessIDs = businessIDs
	return nil
}
