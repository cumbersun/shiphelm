package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/event"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	qualitySessionOwner   = "11111111-1111-4111-8111-111111111111"
	qualitySessionOther   = "22222222-2222-4222-8222-222222222222"
	qualitySessionFile    = "selected-prd"
	qualitySessionObject  = "test/selected.md"
	qualitySessionContent = "# Selected PRD for E12\n\nSelected material belongs to this work item.\n"
)

type qualitySessionAuth struct{ auth.Center }

func (qualitySessionAuth) VerifyToken(_ context.Context, token string) (string, string, string, error) {
	switch token {
	case "fixture-cookie", "fixture-custom-cookie", "fixture-bearer":
		return "owner", "fixture-session", qualitySessionOwner, nil
	case "fixture-other":
		return "other", "fixture-session", qualitySessionOther, nil
	default:
		return "", "", "", fmt.Errorf("unrecognized synthetic session")
	}
}

func (qualitySessionAuth) RefreshSession(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}

type qualitySessionUsers struct{ model.UsersModel }

func (qualitySessionUsers) FindOne(_ context.Context, id string) (*model.Users, error) {
	return &model.Users{Id: id, Status: "ACTIVE"}, nil
}

type qualitySessionArtifacts struct {
	repo.TaskArtifactRepository
	records []repo.ArtifactRecord
}

func (s qualitySessionArtifacts) ListByWorkItem(_ context.Context, id, _ string) ([]repo.ArtifactRecord, error) {
	if id != "source" {
		return nil, fmt.Errorf("unexpected artifact scope: %s", id)
	}
	return s.records, nil
}

type qualitySessionStorage struct{ storage.Client }

func (qualitySessionStorage) Get(_ context.Context, key string) ([]byte, error) {
	if key != qualitySessionObject {
		return nil, fmt.Errorf("unexpected object key: %s", key)
	}
	return []byte(qualitySessionContent), nil
}

// Mongo's mocked wire connection has one response queue. Hold the worker's
// first read until the HTTP response returns so the two readers cannot race.
func TestRegisteredQualityReviewSession(t *testing.T) {
	const reselect = `{"cycleId":"old-cycle","roundId":"","expectedArtifactId":"","expectedChecksum":"","artifactId":"selected-prd"}`
	for _, tc := range []struct {
		name, route, body, cookieName, cookie, bearer, user, wantSession string
		status                                                           int
		errorCode                                                        string
	}{
		{name: "reselect/default-cookie", route: "reselect", body: reselect, cookie: "fixture-cookie", user: qualitySessionOwner, wantSession: "fixture-cookie", status: http.StatusAccepted},
		{name: "reselect/custom-cookie-before-bearer", route: "reselect", body: reselect, cookieName: "test_aicp", cookie: "fixture-custom-cookie", bearer: "fixture-other", user: qualitySessionOwner, wantSession: "fixture-custom-cookie", status: http.StatusAccepted},
		{name: "reselect/bearer-auth-is-not-an-mcp-session", route: "reselect", body: reselect, bearer: "fixture-bearer", user: qualitySessionOwner, status: http.StatusAccepted},
		{name: "reselect/no-auth", route: "reselect", body: reselect, status: http.StatusUnauthorized},
		{name: "reselect/not-source-owner", route: "reselect", body: reselect, cookie: "fixture-other", user: qualitySessionOther, status: http.StatusForbidden, errorCode: "REVIEW_FORBIDDEN"},
		{name: "reselect/stale-cycle", route: "reselect", body: strings.Replace(reselect, "old-cycle", "stale-cycle", 1), cookie: "fixture-cookie", user: qualitySessionOwner, status: http.StatusConflict, errorCode: "QUALITY_CYCLE_STALE"},
		{name: "reselect/foreign-material", route: "reselect", body: strings.Replace(reselect, "selected-prd", "foreign-prd", 1), cookie: "fixture-cookie", user: qualitySessionOwner, status: http.StatusConflict, errorCode: "QUALITY_ARTIFACT_STALE"},
		{name: "start/session", route: "start", body: `{"artifactId":"selected-prd"}`, cookie: "fixture-cookie", user: qualitySessionOwner, wantSession: "fixture-cookie", status: http.StatusAccepted},
		{name: "retry/session", route: "retry", cookie: "fixture-cookie", user: qualitySessionOwner, wantSession: "fixture-cookie", status: http.StatusAccepted},
		{name: "confirm-all/session", route: "confirm-all", cookie: "fixture-cookie", user: qualitySessionOwner, wantSession: "fixture-cookie", status: http.StatusAccepted},
	} {
		releaseWorker := make(chan struct{})
		workerDone := make(chan struct{})
		mongoFixture := &qualitySessionMongo{releaseWorker: releaseWorker, done: workerDone}
		mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
		mt.RunOpts(tc.name, mtest.NewOptions().ClientOptions(options.Client().SetMonitor(mongoFixture.monitor())), func(mt *mtest.T) {
			mongoFixture.mt = mt
			checksum := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(qualitySessionContent)))
			artifact := review.QualityArtifactRef{ArtifactID: qualitySessionFile, ObjectKey: qualitySessionObject, Checksum: checksum, Format: "md", FileName: "selected.md"}
			completed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			mongoFixture.unit = review.QualityReviewUnit{
				UnitID: "unit", CycleID: "old-cycle", CycleNo: 1, Status: review.QualityFailed,
				Error:            &review.QualityReviewError{Code: "QUALITY_PRD_REQUIRED"},
				ReviewWorkItemID: "quality", RequirementID: "req", SourceWorkItemID: "source",
				SourceCompletionVersion: "source:" + completed.Format(time.RFC3339Nano),
			}
			switch tc.route {
			case "start":
				mongoFixture.unit.Status, mongoFixture.unit.CycleID = review.QualityWaitingSource, ""
			case "retry":
				mongoFixture.unit.WorkingArtifact = &artifact
			case "confirm-all":
				mongoFixture.unit.Status, mongoFixture.unit.CurrentRoundID, mongoFixture.unit.CurrentRoundNo = review.QualityPendingActions, "round", 1
				mongoFixture.unit.WorkingArtifact = &artifact
			}
			body := tc.body
			if body == "" {
				body = fmt.Sprintf(`{"cycleId":"old-cycle","roundId":%q,"expectedArtifactId":"selected-prd","expectedChecksum":%q}`, mongoFixture.unit.CurrentRoundID, checksum)
			}

			db, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer db.Close()
			mock.MatchExpectationsInOrder(false)
			pg, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			if tc.user != "" {
				expectQualitySessionRead(mock, tc.user, completed)
			}
			if tc.status == http.StatusAccepted {
				expectQualitySessionDispatch(mock, tc.route, completed)
			}

			var calls, waits atomic.Int32
			type runRequest struct {
				header http.Header
				body   []byte
				status int
			}
			runRequests := make(chan runRequest, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch r.Method + " " + r.URL.Path {
				case "POST /threads":
					_, _ = io.WriteString(w, `{"thread_id":"fixture-thread"}`)
				case "POST /threads/fixture-thread/runs/wait":
					if waits.Add(1) != 1 {
						mt.Error("unexpected additional run")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					body, readErr := io.ReadAll(r.Body)
					if readErr != nil {
						mt.Errorf("read synthetic run input: %v", readErr)
					}
					status, reply := http.StatusOK, `{}`
					if r.Header.Get("X-Limen-Codrive-Token") == "" {
						status, reply = http.StatusUnprocessableEntity, `{"error":"MCP_USER_CONTEXT_REQUIRED"}`
					}
					runRequests <- runRequest{r.Header.Clone(), body, status}
					w.WriteHeader(status)
					_, _ = io.WriteString(w, reply)
				case "GET /threads/fixture-thread/files/download":
					// This test ends at admission; no model runs to produce a file.
					http.NotFound(w, r)
				default:
					mt.Errorf("unexpected upstream endpoint: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			selected := repo.ArtifactRecord{ID: qualitySessionFile, WorkItemID: "source", ArtifactType: "FINAL", ArtifactKind: "FILE", Format: "md", FileName: "selected.md", ObjectKey: qualitySessionObject, ChecksumSHA256: checksum}
			foreign := selected
			foreign.ID, foreign.WorkItemID = "foreign-prd", "other-source"
			service := &svc.ServiceContext{
				DefaultDB: pg, MongoDB: mt.DB, AuthCenter: qualitySessionAuth{}, BusinessScopeRepo: repo.NewBusinessScopeRepo(pg),
				ModelStores:          svc.ModelStores{UsersModel: qualitySessionUsers{}, AuditRulesModel: emptyAuditRulesModel{}},
				RoleAssignmentsModel: model.NewRoleAssignmentsModel(sqlx.NewSqlConnFromDB(db)),
				TaskArtifactRepo:     qualitySessionArtifacts{records: []repo.ArtifactRecord{foreign, selected}}, StorageClient: qualitySessionStorage{},
			}
			service.Config.Auth.CookieName = tc.cookieName
			ai := &service.Config.RequirementReviewAI
			ai.Enabled, ai.BaseURL, ai.AssistantID, ai.ModelName, ai.LimenToken, ai.QualityTimeoutSeconds = true, upstream.URL, "test-assistant", "test-model", "fixture-business", 8
			server := rest.MustNewServer(rest.RestConf{})
			RegisterOuterRoutes(server, service)
			route := findRoute(server.Routes(), http.MethodPost, "/api/quality-review-work-items/:workItemId/"+tc.route)
			if route == nil {
				mt.Fatal("quality review route is not registered")
			}
			r := router.NewRouter()
			if err := r.Handle(route.Method, route.Path, route.Handler); err != nil {
				mt.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/quality-review-work-items/quality/"+tc.route, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Limen-Codrive-Token", "fixture-client-supplied-header")
			if tc.cookie != "" {
				name := tc.cookieName
				if name == "" {
					name = "aicp_token"
				}
				request.AddCookie(&http.Cookie{Name: name, Value: tc.cookie})
			}
			if tc.bearer != "" {
				request.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			response := httptest.NewRecorder()
			r.ServeHTTP(response, request)
			cancel()
			close(releaseWorker)
			if tc.status == http.StatusAccepted && response.Code == http.StatusAccepted {
				select {
				case <-workerDone:
				case <-time.After(10 * time.Second):
					mt.Fatal("worker did not finalize the simulated run")
				}
				// The monitor runs before the driver releases its implicit session.
				for deadline := time.Now().Add(time.Second); mt.Client.NumberSessionsInProgress() != 0; {
					if time.Now().After(deadline) {
						mt.Fatal("worker did not release its Mongo session")
					}
					time.Sleep(time.Millisecond)
				}
			}
			if response.Code != tc.status {
				mt.Fatalf("route status=%d, want %d: %s", response.Code, tc.status, response.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
			if tc.status != http.StatusAccepted {
				if tc.errorCode != "" {
					var payload struct{ Data review.ReviewErrorData }
					if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || payload.Data.Code != tc.errorCode {
						mt.Fatalf("expected %s, got %s (%v)", tc.errorCode, response.Body.String(), err)
					}
				}
				if calls.Load() != 0 || mongoFixture.updates != 0 {
					mt.Fatal("rejected request reached Limen or mutated the review")
				}
				return
			}

			var queued struct {
				Data review.QualityReviewViewResponse
			}
			if err := json.Unmarshal(response.Body.Bytes(), &queued); err != nil {
				mt.Fatal(err)
			}
			q := queued.Data
			if q.Status != review.QualityWaitingAI || q.SourceWorkItem.WorkItemID != "source" || q.WorkingArtifact == nil ||
				q.WorkingArtifact.ArtifactID != artifact.ArtifactID || q.WorkingArtifact.Checksum != checksum ||
				(tc.route == "reselect" && (q.CycleID == "" || q.CycleID == "old-cycle" || q.CurrentRoundID != "")) {
				mt.Fatalf("route did not queue the selected PRD: %s", response.Body.String())
			}
			if waits.Load() != 1 {
				mt.Fatalf("runs/wait calls = %d, want 1", waits.Load())
			}
			observed := <-runRequests
			if observed.header.Get("X-Limen-Codrive-Token") != tc.wantSession {
				mt.Errorf("runs/wait did not carry the expected request session (header present: %t; fake admission HTTP %d)", observed.header.Get("X-Limen-Codrive-Token") != "", observed.status)
			}
			if observed.header.Get("X-Gate-User-Id") != tc.user || observed.header.Get("X-Limen-Token") != "fixture-business" ||
				observed.header.Get("Authorization") != "" || observed.header.Get("Cookie") != "" {
				mt.Fatal("runs/wait changed the identity or did not keep credentials in their designated headers")
			}
			var run struct {
				AssistantID string `json:"assistant_id"`
				Metadata    map[string]string
				Config      struct {
					Configurable struct {
						Expert []string `json:"expert_mode"`
						Model  string   `json:"model_name"`
					}
				}
				Input struct {
					Messages []struct {
						ID   string
						Meta map[string]string `json:"additional_kwargs"`
					}
				}
			}
			if err := json.Unmarshal(observed.body, &run); err != nil {
				mt.Fatal(err)
			}
			config := run.Config.Configurable
			if run.AssistantID != "test-assistant" || config.Model != "test-model" || len(config.Expert) != 1 || config.Expert[0] != review.ExpertModeReqCheck {
				mt.Fatal("runs/wait changed its expert, assistant or model")
			}
			if len(run.Input.Messages) != 1 || len(mongoFixture.unit.Attempts) != 1 {
				mt.Fatal("expected one new attempt and one human message")
			}
			attempt, message := mongoFixture.unit.Attempts[0], run.Input.Messages[0]
			if err := uuid.Validate(attempt.TraceID); err != nil || attempt.TriggeredBy != tc.user || attempt.MessageID == "" || attempt.MessageID != message.ID ||
				attempt.TraceID != run.Metadata["x-gate-trace-id"] || attempt.TraceID != message.Meta["x_gate_trace_id"] {
				mt.Fatal("outbound identity, message ID or trace did not match the queued attempt")
			}
			if !strings.Contains(string(observed.body), "Selected PRD for E12") {
				mt.Fatal("run did not contain the selected Markdown")
			}
			for _, token := range []string{"fixture-cookie", "fixture-custom-cookie", "fixture-bearer", "fixture-business"} {
				if strings.Contains(string(observed.body), token) {
					mt.Fatal("credential leaked to model input")
				}
			}
			wantStatus, wantFailure := http.StatusOK, "AI_RESULT_FILE_MISSING"
			if tc.wantSession == "" {
				wantStatus, wantFailure = http.StatusUnprocessableEntity, "AI_LIMEN_REQUEST_REJECTED"
			}
			if observed.status != wantStatus || mongoFixture.failureCode != wantFailure {
				mt.Errorf("fixture admission HTTP %d, stored outcome %s; want HTTP %d and %s", observed.status, mongoFixture.failureCode, wantStatus, wantFailure)
			}
		})
	}
}

func expectQualitySessionRead(mock sqlmock.Sqlmock, user string, completed time.Time) {
	mock.ExpectQuery(`SELECT EXISTS .*FROM role_assignments`).WithArgs(user).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(`SELECT count\(\*\) FROM user_group_members ugm`).WithArgs(user).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT distinct r.category FROM user_roles ur`).WithArgs(user).WillReturnRows(sqlmock.NewRows([]string{"category"}))
	mock.ExpectQuery(`SELECT "user_group_id" FROM "user_group_members"`).WithArgs(user).WillReturnRows(sqlmock.NewRows([]string{"user_group_id"}))
	mock.ExpectQuery(`SELECT "id" FROM "spaces" WHERE .*is_default`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT id, requirement_id, requirement_node_id, source_work_item_id`).WithArgs("quality").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "source_work_item_id", "status", "review_type"}).AddRow("quality", "req", "source", "pending", review.TypeRequirementQuality))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirements`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`SELECT id, title, COALESCE\(assignee_user_id`).WithArgs("source").WillReturnRows(qualitySessionSourceRows(completed))
}

func expectQualitySessionDispatch(mock sqlmock.Sqlmock, route string, completed time.Time) {
	project := func() {
		mock.ExpectExec(`UPDATE work_items`).WithArgs("in_progress", "in_progress", sqlmock.AnyArg(), "in_progress", sqlmock.AnyArg(), sqlmock.AnyArg(), "quality").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	project()
	if route == "start" || route == "reselect" {
		project()
	}
	mock.ExpectQuery(`SELECT id FROM work_items WHERE source_work_item_id`).WithArgs("source", review.TypeRequirementCollaborationAssessment).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	for i := 0; i < 2; i++ { // worker admission and guarded failure finalization
		mock.ExpectQuery(`SELECT COUNT\(\*\) FROM requirements`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		mock.ExpectQuery(`SELECT s.id, s.title, COALESCE\(s.assignee_user_id`).WithArgs("quality", "source").WillReturnRows(qualitySessionSourceRows(completed))
	}
	mock.ExpectQuery(`SELECT COALESCE\(assignee_user_id::text`).WithArgs("source").WillReturnRows(sqlmock.NewRows([]string{"assignee_user_id"}).AddRow(qualitySessionOwner))
}

func qualitySessionSourceRows(completed time.Time) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "title", "assignee_user_id", "status", "completed_at"}).AddRow("source", "Product design", qualitySessionOwner, "completed", completed)
}

// Read back only the state needed by the real quality store and worker. The
// generated cycle and attempt identifiers come from the actual Mongo commands.
type qualitySessionMongo struct {
	mt            *mtest.T
	unit          review.QualityReviewUnit
	releaseWorker <-chan struct{}
	done          chan struct{}
	updates       int
	failureCode   string
}

func (s *qualitySessionMongo) monitor() *event.CommandMonitor {
	return &event.CommandMonitor{
		Started: func(ctx context.Context, e *event.CommandStartedEvent) {
			if ctx.Value(ctxkey.UserIDKey) == nil && (e.CommandName == "find" || e.CommandName == "update") {
				<-s.releaseWorker
			}
			switch e.CommandName {
			case "find":
				collection := e.Command.Lookup("find").StringValue()
				var rows []bson.D
				var row any
				switch collection {
				case review.QualityUnitsCollection:
					row = s.unit
				case review.QualityRoundsCollection:
					if s.unit.CurrentRoundID != "" {
						row = review.QualityReviewRound{RoundID: s.unit.CurrentRoundID, AIResult: review.QualityAIResult{ReviewState: "completed"}}
					}
				case review.InstancesCollection:
				default:
					s.mt.Errorf("unexpected Mongo query: %s", collection)
				}
				if row != nil {
					data, _ := bson.Marshal(row)
					var doc bson.D
					if err := bson.Unmarshal(data, &doc); err != nil {
						s.mt.Errorf("encode fixture row: %v", err)
					}
					rows = append(rows, doc)
				}
				s.mt.AddMockResponses(mtest.CreateCursorResponse(0, s.mt.DB.Name()+"."+collection, mtest.FirstBatch, rows...))
			case "update":
				s.updates++
				ops, _ := e.Command.Lookup("updates").Array().Values()
				update := ops[0].Document().Lookup("u").Document()
				set := update.Lookup("$set").Document()
				if cycle, ok := set.Lookup("cycleId").StringValueOK(); ok {
					s.unit.CycleID, s.unit.Status, s.unit.Error = cycle, review.QualityWaitingAI, nil
					s.unit.CurrentRoundID, s.unit.CurrentRoundNo = "", 0
					var artifact review.QualityArtifactRef
					if err := set.Lookup("workingArtifact").Unmarshal(&artifact); err != nil {
						s.mt.Errorf("read selected artifact from cycle update: %v", err)
					}
					s.unit.WorkingArtifact = &artifact
					if version, ok := set.Lookup("sourceCompletionVersion").StringValueOK(); ok {
						s.unit.SourceCompletionVersion = version
					}
				}
				if push, ok := update.Lookup("$push").DocumentOK(); ok {
					var attempt review.QualityAttempt
					if err := push.Lookup("attempts").Unmarshal(&attempt); err != nil {
						s.mt.Errorf("read queued attempt: %v", err)
					}
					s.unit.Attempts = append(s.unit.Attempts, attempt)
					s.unit.Status = review.QualityWaitingAI
				}
				if failure, ok := set.Lookup("error").DocumentOK(); ok {
					s.failureCode = failure.Lookup("code").StringValue()
				}
				s.mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}))
			}
		},
		Succeeded: func(_ context.Context, e *event.CommandSucceededEvent) {
			if e.CommandName == "find" && s.failureCode != "" {
				close(s.done)
			}
		},
	}
}
