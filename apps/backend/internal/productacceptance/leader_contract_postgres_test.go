package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestLeaderBusinessMappingContractsPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance people fixture")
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
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_people_") {
		t.Fatal("dedicated people fixture required", err)
	}
	for _, scenario := range []string{"one Leader multiple roots and three levels", "duplicate root", "duplicate secondary", "duplicate normalized key", "third-level configuration", "secondary overrides root", "secondary without root", "secondary overrides invalid root", "invalid secondary does not fall back", "missing mapping", "inactive Leader", "deleted Leader", "broken hierarchy", "cyclic hierarchy", "inactive ancestor"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			tx := db.WithContext(ctx).Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(q string, args ...any) {
				t.Helper()
				if err := tx.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			root, middle, leaf, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			a, b, pmo := uuid.NewString(), uuid.NewString(), uuid.NewString()
			keyA, keyB := "leader-a-"+uuid.NewString(), "leader-b-"+uuid.NewString()
			exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, root, other)
			exec(`INSERT INTO business(id,parent_id,status) VALUES (?,?,'ACTIVE'),(?,?,'ACTIVE')`, middle, root, leaf, middle)
			exec(`INSERT INTO users(id,user_key,status) VALUES (?,?,'ACTIVE'),(?,?,'ACTIVE'),(?,?,'ACTIVE')`, a, keyA, b, keyB, pmo, "pmo-"+uuid.NewString())
			store := NewStore(tx)
			baseline, err := store.ResolveRoster(ctx, map[string][]string{keyA: {root}}, pmo, []string{leaf})
			if err != nil || baseline.Leaders[leaf] != a || len(baseline.BusinessPaths[leaf]) != 3 {
				t.Fatal("baseline", baseline, err)
			}
			mapping := map[string][]string{keyA: {root}}
			requested := []string{leaf}
			globalFailure := false
			wantLeaders := map[string]string{}
			switch scenario {
			case "one Leader multiple roots and three levels":
				mapping[keyA] = []string{root, other}
				requested = []string{root, middle, leaf, other}
			case "duplicate root":
				mapping[keyB] = []string{root}
				globalFailure = true
			case "duplicate secondary":
				mapping[keyA] = []string{root, middle}
				mapping[keyB] = []string{middle}
				globalFailure = true
			case "duplicate normalized key":
				mapping[" "+keyA+" "] = []string{other}
				globalFailure = true
			case "third-level configuration":
				mapping[keyA] = []string{leaf}
			case "secondary overrides root":
				mapping[keyB] = []string{middle}
				sibling := uuid.NewString()
				exec(`INSERT INTO business(id,parent_id,status) VALUES (?,?,'ACTIVE')`, sibling, root)
				requested = []string{root, middle, leaf, sibling}
				wantLeaders = map[string]string{root: a, middle: b, leaf: b, sibling: a}
			case "secondary without root":
				mapping = map[string][]string{keyB: {middle}}
				requested = []string{middle, leaf}
				wantLeaders = map[string]string{middle: b, leaf: b}
			case "secondary overrides invalid root":
				mapping[keyB] = []string{middle}
				exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, a)
				wantLeaders[leaf] = b
			case "invalid secondary does not fall back":
				mapping[keyB] = []string{middle}
				exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, b)
			case "missing mapping":
				mapping[keyA] = []string{other}
			case "inactive Leader":
				exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, a)
			case "deleted Leader":
				exec(`UPDATE users SET deleted_at=clock_timestamp() WHERE id=?`, a)
			case "broken hierarchy":
				exec(`UPDATE business SET parent_id=? WHERE id=?`, uuid.NewString(), middle)
			case "cyclic hierarchy":
				exec(`UPDATE business SET parent_id=? WHERE id=?`, leaf, middle)
			case "inactive ancestor":
				exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, root)
			}
			// Current batches resolve fallback PMO per requirement, never from
			// the retired global PMO setting still present in this legacy config.
			resolved, err := store.ResolveRoster(ctx, mapping, "", requested)
			if globalFailure {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatal("conflicting mapping accepted", resolved, err)
				}
			} else if len(wantLeaders) > 0 {
				if err != nil || len(resolved.Errors) != 0 || !reflect.DeepEqual(resolved.Leaders, wantLeaders) {
					t.Fatal("secondary precedence or root fallback failed", resolved, wantLeaders, err)
				}
			} else if scenario == "one Leader multiple roots and three levels" {
				if err != nil || len(resolved.Errors) != 0 || resolved.PMOUserID != "" {
					t.Fatal("valid multi-root mapping failed", resolved, err)
				}
				for _, id := range requested {
					if resolved.Leaders[id] != a {
						t.Fatal("wrong Leader for root/descendant", id, resolved)
					}
				}
				if !reflect.DeepEqual(resolved.BusinessPaths[leaf], []string{leaf, middle, root}) || !reflect.DeepEqual(resolved.BusinessPaths[middle], []string{middle, root}) || !reflect.DeepEqual(resolved.BusinessPaths[other], []string{other}) {
					t.Fatal("wrong first-level ancestry", resolved.BusinessPaths)
				}
			} else if err != nil || resolved.Leaders[leaf] != "" || resolved.Errors[leaf] == "" {
				t.Fatal("invalid mapping silently reused prior Leader", resolved, err)
			}
			config, err := json.Marshal(map[string]any{"LeaderBusinesses": mapping, "PMOUserID": pmo})
			if err != nil {
				t.Fatal(err)
			}
			run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "leader-contract-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC), ConfigSnapshot: config, Seed: 107})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := store.AcquireRunLease(ctx, run.ID, "leader-contract-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			// Qualification is supplied as a dependency fixture; this test
			// exercises real business/user resolution and roster persistence.
			for _, business := range requested {
				id := uuid.NewString()
				facts, _ := json.Marshal(FrozenFacts{RequirementID: id, BusinessID: business})
				exec(`INSERT INTO product_acceptance_run_candidates(run_id,requirement_id,revision,facts,qualification_hash) VALUES (?,?,1,?::jsonb,'people-input')`, run.ID, id, string(facts))
			}
			exec(`UPDATE product_acceptance_runs SET candidate_snapshot_complete=true WHERE id=?`, run.ID)
			persisted, err := store.SnapshotRunRoster(ctx, run.ID, "leader-contract-worker", lease.FencingToken)
			if globalFailure {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatal("invalid mapping persisted", persisted, err)
				}
				var absent bool
				if err := tx.Raw(`SELECT reviewer_roster IS NULL FROM product_acceptance_runs WHERE id=?`, run.ID).Scan(&absent).Error; err != nil || !absent {
					t.Fatal("partial roster published", absent, err)
				}
			} else {
				if err != nil || !reflect.DeepEqual(resolved, persisted) {
					t.Fatal("snapshot changed resolution or dropped diagnostics", persisted, err)
				}
				var encoded json.RawMessage
				if err := tx.Table("product_acceptance_runs").Select("reviewer_roster").Where("id=?", run.ID).Row().Scan(&encoded); err != nil {
					t.Fatal(err)
				}
				var stored ReviewerRoster
				if err := json.Unmarshal(encoded, &stored); err != nil || !reflect.DeepEqual(resolved, stored) {
					t.Fatal("stored roster contract", stored, err)
				}
				if len(wantLeaders) > 0 {
					exec(`UPDATE users SET user_key=? WHERE id=?`, "changed-"+keyB, b)
					recovered, err := store.SnapshotRunRoster(ctx, run.ID, "leader-contract-worker", lease.FencingToken)
					if err != nil || !reflect.DeepEqual(persisted, recovered) {
						t.Fatal("secondary roster changed during recovery", recovered, err)
					}
				}
			}
		})
	}
}
