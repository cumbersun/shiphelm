package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/testutil/inspectionstore"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const inspectionAdminTestToken = "inspection-admin-test-token"

func inspectionTestRoute(t *testing.T, db *gorm.DB) http.HandlerFunc {
	t.Helper()
	server, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	s := &svc.ServiceContext{DefaultDB: db, InspectionCredentials: inspectionTestCredentials(t), Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: inspectionAdminTestToken}, RequestEvent: config.RequestEventConf{Enabled: &enabled}}}
	RegisterInnerRoutes(server, s)
	route := findRoute(server.Routes(), http.MethodPut, "/internal/v1/inspection/users/:key")
	if route == nil {
		t.Fatal("inspection user creation route missing from Inner")
	}
	return route.Handler
}

func TestInspectionUserRouteAcceptsAdminTokenWithoutPlatformSession(t *testing.T) {
	handler := inspectionTestRoute(t, nil)
	w := callInspectionUser(handler, "api", `{"displayName":"巡检"}`)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "INTERNAL_ADMIN_AUTH_UNAVAILABLE") {
		t.Fatalf("want handler-level 503 without DB, got %d", w.Code)
	}
}

func TestInspectionUserRejectsInvalidRequestsAndVerboseResponseLogging(t *testing.T) {
	for _, tc := range []struct{ key, body string }{
		{"bad_key", `{"displayName":"probe"}`},
		{"api", `{}`},
		{"api", `{"displayName":"probe","systemAdmin":true}`},
		{"api", `{"displayName":"probe"} {}`},
		{"api", `{"displayName":"` + strings.Repeat("a", 65) + `"}`},
	} {
		w := callInspectionUser(PutInspectionUserHandler(&svc.ServiceContext{}), tc.key, tc.body)
		if w.Code != 400 {
			t.Fatalf("invalid input status=%d", w.Code)
		}
	}
	s := &svc.ServiceContext{Config: config.Config{Inner: rest.RestConf{Verbose: true}}}
	w := callInspectionUser(PutInspectionUserHandler(s), "api", `{"displayName":"probe"}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "verbose") {
		t.Fatal("credential issuance must refuse response-body logging")
	}
}

func callInspectionUser(handler http.HandlerFunc, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPut, "/internal/v1/inspection/users/"+key, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Internal-Admin-Token", inspectionAdminTestToken)
	r = pathvar.WithVars(r, map[string]string{"key": key})
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

func inspectionPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("INSPECTION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("INSPECTION_TEST_POSTGRES_DSN not set (dedicated test PostgreSQL URL)")
	}
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	schema := "inspection_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := root.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		root.Exec("DROP SCHEMA " + schema + " CASCADE")
		conn, _ := root.DB()
		_ = conn.Close()
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	t.Cleanup(func() { _ = conn.Close() })
	// Use the repository's real users DDL and uniqueness constraints.
	ddl, err := os.ReadFile("../../../../scripts/sql/V001__init_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(ddl)
	if err := db.Exec(text[strings.Index(text, "create table users ("):strings.Index(text, "create table roles (")]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(text[strings.Index(text, "create table roles ("):strings.Index(text, "create table skills (")]).Error; err != nil {
		t.Fatal(err)
	}
	roleDDL, err := os.ReadFile("../../../../scripts/sql/V005__user_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(roleDDL)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE request_events (request_id text, trace_id text, env text, method text, path text, user_id uuid, username text, request_body jsonb, response_body jsonb, status_code int, status text, completed_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func TestInspectionUsersPostgresCreateReuseAndRejectUnavailable(t *testing.T) {
	db := inspectionPostgres(t)
	handler := inspectionTestRoute(t, db)
	type result struct {
		Code int `json:"code"`
		Data struct {
			UserID    string `json:"userId"`
			Token     string `json:"token"`
			TokenHash string `json:"tokenHash"`
			Created   bool   `json:"created"`
		} `json:"data"`
	}
	const parallel = 6
	responses := make(chan *httptest.ResponseRecorder, parallel)
	var wg sync.WaitGroup
	for i := 0; i < parallel; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses <- callInspectionUser(handler, "production-api", `{"displayName":"巡检用户"}`)
		}()
	}
	wg.Wait()
	close(responses)
	tokens := map[string]bool{}
	userID := ""
	created := 0
	for response := range responses {
		if response.Code != 200 && response.Code != 201 {
			t.Fatalf("creation failed: %d %s", response.Code, response.Body.String())
		}
		var body result
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != response.Code {
			t.Fatal("envelope status mismatch")
		}
		if userID == "" {
			userID = body.Data.UserID
		}
		if userID != body.Data.UserID || uuid.Validate(userID) != nil {
			t.Fatal("concurrent calls created different users")
		}
		if body.Data.Created {
			created++
		}
		if !strings.HasPrefix(body.Data.Token, "insp_") || tokens[body.Data.Token] {
			t.Fatal("every successful call must return a fresh credential")
		}
		tokens[body.Data.Token] = true
		digest := sha256.Sum256([]byte(body.Data.Token))
		if body.Data.TokenHash != hex.EncodeToString(digest[:]) {
			t.Fatal("token/hash mismatch")
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("credential response must not be cached")
		}
	}
	if created != 1 {
		t.Fatalf("created=%d, want one", created)
	}
	var n int64
	if err := db.Table("request_events").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("credential response was persisted by request-event middleware")
	}
	var extra string
	if err := db.Raw("SELECT extra::text FROM users WHERE id = ?", userID).Scan(&extra).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(extra, "token") {
		t.Fatal("credentials must not be persisted in users")
	}
	for _, update := range []string{"status = 'INACTIVE'", "status = 'ACTIVE', deleted_at = now()"} {
		if err := db.Exec("UPDATE users SET "+update+" WHERE id = ?", userID).Error; err != nil {
			t.Fatal(err)
		}
		r := callInspectionUser(handler, "production-api", `{"displayName":"巡检用户"}`)
		if r.Code != http.StatusConflict || strings.Contains(r.Body.String(), "insp_") {
			t.Fatalf("unavailable user status=%d", r.Code)
		}
	}
	other := callInspectionUser(handler, "another-api", `{"displayName":"另一个巡检用户"}`)
	if other.Code != http.StatusCreated {
		t.Fatalf("different key should create user, status=%d", other.Code)
	}
}

func TestInspectionUsersPostgresConflictsDoNotCreateOrTakeOverUsers(t *testing.T) {
	db := inspectionPostgres(t)
	handler := inspectionTestRoute(t, db)
	first := callInspectionUser(handler, "first", `{"displayName":"unique-display-name"}`)
	if first.Code != 201 {
		t.Fatalf("first creation status=%d", first.Code)
	}
	conflict := callInspectionUser(handler, "second", `{"displayName":"unique-display-name"}`)
	if conflict.Code != 409 {
		t.Fatalf("duplicate display name status=%d", conflict.Code)
	}
	retry := callInspectionUser(handler, "second", `{"displayName":"another-display-name"}`)
	if retry.Code != 201 {
		t.Fatalf("failed transaction left a user behind: %d", retry.Code)
	}
	if err := db.Exec(`INSERT INTO users (user_key, username, status) VALUES ('inspection:existing-person', 'existing-person', 'ACTIVE')`).Error; err != nil {
		t.Fatal(err)
	}
	existing := callInspectionUser(handler, "existing-person", `{"displayName":"try-take-over"}`)
	if existing.Code != 409 || strings.Contains(existing.Body.String(), "insp_") {
		t.Fatal("must not issue credentials for an unrelated existing user")
	}
}

func inspectionTestCredentials(t *testing.T) *inspectionauth.Service {
	t.Helper()
	uri, addr := os.Getenv("INSPECTION_TEST_MONGO_URI"), os.Getenv("INSPECTION_TEST_REDIS_ADDR")
	if uri == "" || addr == "" {
		service, _, _ := inspectionstore.New()
		return service
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	name := "inspection_http_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	db := client.Database(name)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	repo := inspectionauth.NewMongoRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	cache := inspectionauth.NewRedisCache(redis.RedisConf{Host: addr, Type: "node"}, name)
	t.Cleanup(func() { _ = cache.Close() })
	return inspectionauth.NewService(repo, cache)
}
