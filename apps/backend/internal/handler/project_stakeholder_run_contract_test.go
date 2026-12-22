package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/event"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/gorm"
)

const stakeholderContractProject = "11111111-1111-4111-8111-111111111111"
const stakeholderContractActor = "22222222-2222-4222-8222-222222222222"

type blockingStakeholderProjectRepo struct {
	repo.ProjectRepository
	release chan struct{}
}

func (r *blockingStakeholderProjectRepo) Get(ctx context.Context, id string) (repo.ProjectRecord, error) {
	// Only the background analysis has a deadline. Polling can reach this
	// repository before the worker is scheduled.
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		<-r.release
		if ctx.Err() != nil {
			return repo.ProjectRecord{}, ctx.Err()
		}
		return repo.ProjectRecord{}, fmt.Errorf("test downstream unavailable")
	}
	return repo.ProjectRecord{ID: id, SpaceID: "s"}, nil
}

func callStakeholderRun(s *svc.ServiceContext, ctx context.Context, method, query, action string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/projects/"+stakeholderContractProject+"/stakeholder-analysis"+query, nil)
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, stakeholderContractActor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	req = pathvar.WithVars(req.WithContext(ctx), map[string]string{"id": stakeholderContractProject})
	w := httptest.NewRecorder()
	ProjectStakeholderAnalysisHandler(s, action)(w, req)
	return w
}

func TestProjectStakeholderRunHTTPContract(t *testing.T) {
	released := make(chan struct{}, 1)
	client := options.Client().SetMonitor(&event.CommandMonitor{Succeeded: func(_ context.Context, e *event.CommandSucceededEvent) {
		if e.CommandName == "delete" {
			released <- struct{}{}
		}
	}})
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock).ClientOptions(client))
	mt.Run("202 before blocked dependency and poll state", func(mt *mtest.T) {
		p := &blockingStakeholderProjectRepo{release: make(chan struct{})}
		defer close(p.release)
		s := &svc.ServiceContext{DefaultDB: &gorm.DB{}, ProjectRepo: p, MongoDB: mt.DB}
		mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		responses := make(chan *httptest.ResponseRecorder, 1)
		go func() { responses <- callStakeholderRun(s, ctx, http.MethodPost, "?async=1", "analyze") }()
		var start *httptest.ResponseRecorder
		select {
		case start = <-responses:
		case <-time.After(time.Second):
			mt.Fatal("POST did not finish before slow dependency")
		}
		var envelope struct{ Data logic.ProjectStakeholderRun }
		if err := json.Unmarshal(start.Body.Bytes(), &envelope); err != nil || start.Code != 202 || envelope.Data.Status != "running" || envelope.Data.RunID == "" {
			mt.Fatalf("start response %d %s, err %v", start.Code, start.Body.String(), err)
		}
		cancel()
		ns := mt.DB.Name() + ".project_stakeholder_runs"
		addState := func(status string, extra ...bson.E) {
			doc := append(bson.D{{Key: "runId", Value: envelope.Data.RunID}, {Key: "status", Value: status}, {Key: "expiresAt", Value: time.Now().Add(time.Minute)}}, extra...)
			mt.AddMockResponses(mtest.CreateCursorResponse(0, ns, mtest.FirstBatch, doc))
		}
		addState("running")
		got := callStakeholderRun(s, context.Background(), http.MethodGet, "?runId="+envelope.Data.RunID, "latest")
		if got.Code != 200 || !strings.Contains(got.Body.String(), "\"status\":\"running\"") || got.Header().Get("Cache-Control") != "no-store" {
			mt.Fatalf("poll %d %s", got.Code, got.Body.String())
		}
		addState("succeeded", bson.E{Key: "result", Value: logic.ProjectStakeholderAnalysis{ProjectStakeholderConclusion: logic.ProjectStakeholderConclusion{Readable: 1}, Businesses: []logic.ProjectStakeholderSuggestion{{Name: "BE Owner"}}}})
		got = callStakeholderRun(s, context.Background(), http.MethodGet, "?runId="+envelope.Data.RunID, "latest")
		if got.Code != 200 || !strings.Contains(got.Body.String(), "\"status\":\"succeeded\"") || !strings.Contains(got.Body.String(), "BE Owner") {
			mt.Fatalf("poll %d %s", got.Code, got.Body.String())
		}
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 13, Message: "mock internal mongo namespace private-db.project_stakeholder_runs"}))
		got = callStakeholderRun(s, context.Background(), http.MethodGet, "?runId="+envelope.Data.RunID, "latest")
		if got.Code != http.StatusServiceUnavailable || strings.Contains(got.Body.String(), "private-db.project_stakeholder_runs") {
			mt.Errorf("unexpected storage failure response: %d %s", got.Code, got.Body.String())
		}
		mt.AddMockResponses(
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
			mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
		)
		p.release <- struct{}{}
		select {
		case <-released:
		case <-time.After(time.Second):
			mt.Fatal("background analysis did not publish its terminal result and release the slot")
		}
		events := mt.GetAllStartedEvents()
		write := events[len(events)-2]
		if write.CommandName != "insert" {
			mt.Fatalf("expected an independent result write before slot release: %v", write)
		}
		documents, err := write.Command.Lookup("documents").Array().Values()
		if err != nil || len(documents) != 1 {
			mt.Fatalf("expected one terminal record, got %v (%v)", documents, err)
		}
		terminal := documents[0].Document()
		if terminal.Lookup("_id").StringValue() != envelope.Data.RunID ||
			terminal.Lookup("projectId").StringValue() != stakeholderContractProject ||
			terminal.Lookup("status").StringValue() != "failed" {
			mt.Fatalf("unexpected terminal run document: %v", terminal)
		}
		// Starting another run may replace the project slot. The client is
		// still able to address this terminal document directly by run ID.
		addState("succeeded", bson.E{Key: "result", Value: logic.ProjectStakeholderAnalysis{Businesses: []logic.ProjectStakeholderSuggestion{{Name: "BE Owner"}}}})
		got = callStakeholderRun(s, context.Background(), http.MethodGet, "?runId="+envelope.Data.RunID, "latest")
		query := mt.GetAllStartedEvents()[len(events)].Command.Lookup("filter").Document()
		ids, err := query.Lookup("_id", "$in").Array().Values()
		if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "BE Owner") ||
			err != nil || len(ids) != 2 || ids[0].StringValue() != envelope.Data.RunID {
			mt.Fatalf("previous result is not independently addressable: %d %s (%v)", got.Code, got.Body.String(), query)
		}
	})
}
