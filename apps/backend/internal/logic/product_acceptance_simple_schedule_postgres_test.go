package logic

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/lib/pq"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcceptanceSimpleTimerWithoutScheduleTablesPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RELEASE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable empty PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_release_") {
		t.Fatal("disposable release database required", err)
	}
	for _, tc := range []struct {
		historicalLocked bool
		existing         bool
		name             string
		schedule         string
		at               time.Time
		disable          bool
		late             bool
	}{{name: "on-time"},
		{name: "existing interrupted batch stays manual", existing: true},
		{name: "blocked history cannot stop Saturday trigger", historicalLocked: true, schedule: "0 21 * * 6", at: time.Date(2026, 11, 14, 13, 0, 0, 0, time.UTC)},
		{name: "Monday Cron", schedule: "30 18 * * 1", at: time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC)},
		{name: "Sunday Cron", schedule: "0 0 * * 0", at: time.Date(2026, 11, 7, 16, 0, 0, 0, time.UTC)},
		{name: "initial Monday midnight", schedule: "0 0 * * 1", at: time.Date(2026, 11, 1, 16, 0, 0, 0, time.UTC)},
		{name: "disabled before firing", disable: true}, {name: "late restart does not catch up", late: true}} {
		t.Run(tc.name, func(t *testing.T) {
			// A real worker and observer must use separate pooled connections.
			// Never share one transaction/pgx connection across these goroutines.
			databaseName := "product_acceptance_release_timer_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
			if err := db.Exec("CREATE DATABASE " + pq.QuoteIdentifier(databaseName)).Error; err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := db.Exec("DROP DATABASE " + pq.QuoteIdentifier(databaseName) + " WITH (FORCE)").Error; err != nil {
					t.Error(err)
				}
			}()
			connection, err := pgx.ParseConfig(dsn)
			if err != nil {
				t.Fatal(err)
			}
			connection.Database = databaseName
			tx, err := gorm.Open(postgres.New(postgres.Config{Conn: stdlib.OpenDB(*connection)}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			fixtureRaw, err := tx.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer fixtureRaw.Close()
			exec := func(q string) {
				t.Helper()
				if err := tx.Exec(q).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE TABLE activity_outbox(id uuid PRIMARY KEY,operation_id varchar(128) NOT NULL,event_payload jsonb NOT NULL,status varchar(32) NOT NULL DEFAULT 'pending',retry_count integer NOT NULL DEFAULT 0,next_retry_at timestamptz NOT NULL DEFAULT now(),last_error text,created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now());
    CREATE TABLE missions(id uuid PRIMARY KEY,status text DEFAULT 'pending');
    CREATE TABLE work_item_acceptance_reports(id uuid PRIMARY KEY);
    CREATE TABLE requirements(id uuid PRIMARY KEY,deleted_at timestamptz,requirement_type text,project_id uuid,created_by uuid);
    CREATE TABLE users(id uuid PRIMARY KEY,status text,deleted_at timestamptz);
    CREATE TABLE roles(id uuid PRIMARY KEY,role_key text,status text,deleted_at timestamptz);
    CREATE TABLE user_roles(id uuid PRIMARY KEY,user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz);
 CREATE TABLE projects(id uuid PRIMARY KEY,space_id uuid,deleted_at timestamptz);
    CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,title text,deleted_at timestamptz);
    CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,requirement_node_id text,title text,work_item_type text,status text,completed_at timestamptz,deleted_at timestamptz);`)
			body, err := os.ReadFile("../../sql/releases/REQ-5263-preproduction/01_schema.sql")
			if err != nil {
				t.Fatal(err)
			}
			exec(string(body))
			cfg := config.Config{}
			cfg.Mode = "test"
			cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
			cfg.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{SpaceIDs: []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}, Enabled: true, Schedule: "17:00", InitialWeekStart: "2026-11-02"}
			service := &svc.ServiceContext{DefaultDB: tx, Config: cfg}
			scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
			if tc.schedule != "" {
				cfg.ProductAcceptanceReview.Schedule = tc.schedule
				scheduled = tc.at
				service.Config = cfg
			}
			var historicalID string
			if tc.existing || tc.historicalLocked {
				raw, err := json.Marshal(cfg.ProductAcceptanceReview)
				if err != nil {
					t.Fatal(err)
				}
				oldAt := scheduled
				if tc.historicalLocked {
					oldAt = scheduled.AddDate(0, 0, -7)
				}
				previous, created, err := productacceptance.NewStore(tx).EstablishRun(context.Background(), productacceptance.EstablishRunInput{Environment: "test", PolicyKey: acceptancePolicyKey, InitialWeekStart: "2026-11-02", ScheduledAt: oldAt, ConfigSnapshot: raw, Seed: 41})
				if err != nil || !created {
					t.Fatal("could not seed interrupted batch", created, err)
				}
				if tc.historicalLocked {
					historicalID = previous.ID
					held := tx.Begin()
					if held.Error != nil {
						t.Fatal(held.Error)
					}
					defer held.Rollback()
					if err := held.Exec(`SELECT id FROM product_acceptance_runs WHERE id=? FOR UPDATE`, historicalID).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			base := scheduled.Add(-400 * time.Millisecond)
			if tc.late {
				base = scheduled.Add(time.Minute)
			}
			realStart := time.Now()
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() {
				defer close(done)
				runProductAcceptanceWorkerWithClock(ctx, service, func() time.Time { return base.Add(time.Since(realStart)) })
			}()
			defer func() {
				cancel()
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					t.Error("timer did not stop")
				}
			}()
			if tc.disable {
				time.Sleep(100 * time.Millisecond)
				next := cfg
				next.ProductAcceptanceReview.Enabled = false
				service.SetLiveConfig(&next)
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				var rows []productacceptance.Run
				query := tx
				if tc.historicalLocked {
					query = query.Where("scheduled_at=?", scheduled)
				}
				if err := query.Find(&rows).Error; err != nil {
					t.Fatal(err)
				}
				if tc.existing {
					if len(rows) != 1 || rows[0].State != "snapshotting" || rows[0].FencingToken != 0 {
						t.Fatal("existing batch was automatically resumed", rows)
					}
					if time.Since(realStart) > 600*time.Millisecond {
						break
					}
				} else if tc.disable || tc.late {
					if len(rows) != 0 {
						t.Fatal("created a disabled or catch-up batch", rows)
					}
					if time.Since(realStart) > 600*time.Millisecond {
						break
					}
				} else if len(rows) == 1 && rows[0].State == "completed" {
					wantWeek := "2026-11-02"
					if tc.historicalLocked {
						wantWeek = "2026-11-09"
					}
					if rows[0].WeekStart.Format("2006-01-02") != wantWeek || rows[0].InitialWeekStart.Format("2006-01-02") != "2026-11-02" || !rows[0].ScheduledAt.Equal(scheduled) {
						t.Fatal("wrong run identity", rows[0])
					}
					if tc.historicalLocked {
						var old productacceptance.Run
						if err := tx.Where("id=?", historicalID).Take(&old).Error; err != nil || old.State != "snapshotting" || old.FencingToken != 0 {
							t.Fatal("old history was resumed", old, err)
						}
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("timer did not establish and finish a single batch")
				}
				time.Sleep(15 * time.Millisecond)
			}
		})
	}
}
