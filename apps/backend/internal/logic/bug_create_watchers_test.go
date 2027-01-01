package logic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestBugCreateMarshalWatchers(t *testing.T) {
	cases := []struct {
		name     string
		rawJSON  string
		wantJSON string
	}{
		{
			name:     "omitted",
			rawJSON:  `{"title":"omitted watchers"}`,
			wantJSON: `[]`,
		},
		{
			name:     "null",
			rawJSON:  `{"title":"null watchers","watchers":null}`,
			wantJSON: `[]`,
		},
		{
			name:     "empty_array",
			rawJSON:  `{"title":"empty watchers","watchers":[]}`,
			wantJSON: `[]`,
		},
		{
			name:     "non_empty_array",
			rawJSON:  `{"title":"with watchers","watchers":["user-a","user-b"]}`,
			wantJSON: `["user-a","user-b"]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req types.CreateBugReq
			if err := json.Unmarshal([]byte(tc.rawJSON), &req); err != nil {
				t.Fatalf("unmarshal req: %v", err)
			}
			got := marshalBugWatchers(req.Watchers)
			if !got.Valid {
				t.Fatalf("expected Valid=true for %s, got NULL", tc.name)
			}
			if got.String != tc.wantJSON {
				t.Fatalf("got %q, want %q", got.String, tc.wantJSON)
			}
		})
	}
}

func TestBugCreateWatchersPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SHIPHELM_BUG_WATCHERS_TEST_DSN"))
	if dsn == "" {
		t.Skip("requires isolated PG16 database migrated with scripts/sql/shiphelm/migrate.py; set SHIPHELM_BUG_WATCHERS_TEST_DSN")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	rawDB, err := db.DB()
	if err != nil {
		t.Fatalf("underlying sql.DB: %v", err)
	}
	defer rawDB.Close()

	var dbName string
	if err := rawDB.QueryRow("SELECT current_database()").Scan(&dbName); err != nil {
		t.Fatalf("query current_database: %v", err)
	}
	if !strings.Contains(strings.ToLower(dbName), "test") {
		t.Fatalf("refusing to run against non-test database %q", dbName)
	}

	var dataType, isNullable string
	if err := rawDB.QueryRow(`
		SELECT data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'bugs' AND column_name = 'watchers'
	`).Scan(&dataType, &isNullable); err != nil {
		t.Fatalf("inspect bugs.watchers column: %v", err)
	}
	if dataType != "jsonb" || isNullable != "NO" {
		t.Fatalf("expected bugs.watchers to be jsonb NOT NULL, got data_type=%q is_nullable=%q", dataType, isNullable)
	}

	actorID := uuid.NewString()
	outsiderID := uuid.NewString()
	watcher1ID := uuid.NewString()
	watcher2ID := uuid.NewString()
	spaceID := uuid.NewString()
	businessID := uuid.NewString()
	groupID := uuid.NewString()
	memberID := uuid.NewString()

	for _, u := range []struct {
		id       string
		username string
	}{
		{actorID, "bug-creator-" + actorID[:8]},
		{outsiderID, "bug-outsider-" + outsiderID[:8]},
		{watcher1ID, "bug-watcher-1-" + watcher1ID[:8]},
		{watcher2ID, "bug-watcher-2-" + watcher2ID[:8]},
	} {
		if _, err := rawDB.Exec(
			`INSERT INTO users (id, user_key, username, status) VALUES ($1, $2, $2, 'ACTIVE')`,
			u.id, u.username,
		); err != nil {
			t.Fatalf("seed user %s: %v", u.username, err)
		}
	}
	if _, err := rawDB.Exec(
		`INSERT INTO spaces (id, name, created_by, updated_by) VALUES ($1, 'Watchers Test Space', $2, $2)`,
		spaceID, actorID,
	); err != nil {
		t.Fatalf("seed space: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO business (id, name, status, created_by, updated_by) VALUES ($1, 'Watchers Test Biz', 'ACTIVE', $2, $2)`,
		businessID, actorID,
	); err != nil {
		t.Fatalf("seed business: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO space_business (space_id, business_id) VALUES ($1, $2)`,
		spaceID, businessID,
	); err != nil {
		t.Fatalf("seed space_business: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO user_groups (id, name, space_id, created_by, updated_by) VALUES ($1, 'Watchers Test Group', $2, $3, $3)`,
		groupID, spaceID, actorID,
	); err != nil {
		t.Fatalf("seed user_groups: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO user_group_members (id, user_id, user_group_id) VALUES ($1, $2, $3)`,
		memberID, actorID, groupID,
	); err != nil {
		t.Fatalf("seed user_group_members: %v", err)
	}

	serviceCtx := &svc.ServiceContext{
		DefaultDB:         db,
		ModelStores:       svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(rawDB)), db),
		BusinessRepo:      repo.NewBusinessRepository(db),
		BusinessScopeRepo: repo.NewBusinessScopeRepo(db),
	}

	authCtx := func(uid string) context.Context {
		ctx := context.Background()
		ctx = context.WithValue(ctx, ctxkey.UserIDKey, uid)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_space_ids":    []string{spaceID},
			"authorized_business_ids": []string{businessID},
		})
		return ctx
	}

	createCases := []struct {
		name           string
		watchersField  string
		wantWatchersDB []string
	}{
		{
			name:           "omitted_watchers",
			watchersField:  "",
			wantWatchersDB: []string{},
		},
		{
			name:           "null_watchers",
			watchersField:  `,"watchers":null`,
			wantWatchersDB: []string{},
		},
		{
			name:           "empty_watchers",
			watchersField:  `,"watchers":[]`,
			wantWatchersDB: []string{},
		},
		{
			name:           "non_empty_watchers",
			watchersField:  `,"watchers":["` + watcher1ID + `","` + watcher2ID + `"]`,
			wantWatchersDB: []string{watcher1ID, watcher2ID},
		},
	}

	for _, tc := range createCases {
		t.Run(tc.name, func(t *testing.T) {
			rawBody := `{
				"title": "PG16 ` + tc.name + `",
				"description": "synthetic create without collaborationBusinessIds",
				"severity": "NORMAL",
				"bugType": "FUNCTIONAL",
				"clientType": ["web"],
				"discoveryMethod": "MANUAL",
				"discoveryPhase": "TEST",
				"spaceId": "` + spaceID + `",
				"primaryBusinessId": "` + businessID + `"` + tc.watchersField + `
			}`
			var req types.CreateBugReq
			if err := json.Unmarshal([]byte(rawBody), &req); err != nil {
				t.Fatalf("unmarshal create req: %v", err)
			}

			l := NewBugLogic(authCtx(actorID), serviceCtx)
			resp, err := l.Create(&req, false, true)
			if err != nil {
				t.Fatalf("Create failed: %v", err)
			}
			if resp == nil || resp.Id == "" {
				t.Fatalf("expected created bug with non-empty id, got %+v", resp)
			}

			var storedJSON string
			var jsonType string
			if err := rawDB.QueryRow(
				`SELECT watchers::text, jsonb_typeof(watchers) FROM bugs WHERE id = $1`,
				resp.Id,
			).Scan(&storedJSON, &jsonType); err != nil {
				t.Fatalf("query stored bugs.watchers: %v", err)
			}
			if jsonType != "array" {
				t.Fatalf("expected jsonb_typeof(watchers)='array', got %q (raw=%s)", jsonType, storedJSON)
			}
			var gotIDs []string
			if err := json.Unmarshal([]byte(storedJSON), &gotIDs); err != nil {
				t.Fatalf("unmarshal stored watchers %q: %v", storedJSON, err)
			}
			if !reflect.DeepEqual(gotIDs, tc.wantWatchersDB) {
				t.Fatalf("stored watchers = %v (raw=%s), want %v", gotIDs, storedJSON, tc.wantWatchersDB)
			}
			if len(resp.Watchers) != len(tc.wantWatchersDB) {
				t.Fatalf("resp.Watchers len = %d, want %d (%+v)", len(resp.Watchers), len(tc.wantWatchersDB), resp.Watchers)
			}
		})
	}

	t.Run("unauthorized_space_create_rejected", func(t *testing.T) {
		var beforeCount int
		if err := rawDB.QueryRow(`SELECT count(*) FROM bugs`).Scan(&beforeCount); err != nil {
			t.Fatalf("count bugs before: %v", err)
		}

		req := &types.CreateBugReq{
			Title:             "unauthorized bug create",
			Description:       "outsider should be rejected",
			Severity:          "NORMAL",
			BugType:           "FUNCTIONAL",
			ClientType:        []string{"web"},
			DiscoveryMethod:   "MANUAL",
			DiscoveryPhase:    "TEST",
			SpaceId:           spaceID,
			PrimaryBusinessId: businessID,
			AssigneeUserIds:   []string{actorID},
		}
		l := NewBugLogic(authCtx(outsiderID), serviceCtx)
		resp, err := l.Create(req, true, true)
		if !errors.Is(err, ErrPermSpaceCreate) {
			t.Fatalf("expected ErrPermSpaceCreate for outsider, got resp=%+v err=%v", resp, err)
		}

		var afterCount int
		if err := rawDB.QueryRow(`SELECT count(*) FROM bugs`).Scan(&afterCount); err != nil {
			t.Fatalf("count bugs after: %v", err)
		}
		if afterCount != beforeCount {
			t.Fatalf("unauthorized create inserted bug rows: before=%d after=%d", beforeCount, afterCount)
		}
	})
}
