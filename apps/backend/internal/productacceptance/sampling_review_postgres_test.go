package productacceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Verify the draw's public accounting and immutable decisions through actual
// FreezeRun/SampleRun SQL, with source qualification supplied as frozen facts.
func TestSamplingCrossGradeDecisionsAndReplayPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated sampling fixture")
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
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("isolated fixture required", err)
	}
	cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	// Future scope separates these facts from the preserved 2026 base fixtures.
	ctx := context.Background()
	observedGrades := map[int]bool{}
	observedRequirements := map[string]bool{}
	for seed := int64(0); seed < 32; seed++ {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			store := NewStore(tx)
			run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "sampling-review-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{}`), Seed: seed})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := store.AcquireRunLease(ctx, run.ID, "sampling-review", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			identity := func(label string) string {
				return uuid.NewSHA1(uuid.NameSpaceOID, []byte("sampling-review/"+label)).String()
			}
			line, sharedLine, francis, alice, shared := identity("line"), identity("shared-line"), identity("francis"), identity("alice"), identity("shared-pd")
			// ID order is stable within each input family, so observed alternatives have
			// a consistent meaning across seeds without depending on random UUID order.
			candidates := []struct {
				label, business, pd string
				grade               int
			}{
				{"francis-l2-a", line, francis, 2}, {"francis-l2-b", line, francis, 2},
				{"alice-l2-a", line, alice, 2}, {"alice-l2-b", line, alice, 2}, {"alice-l2-c", line, alice, 2},
				{"francis-l3-a", line, francis, 3}, {"francis-l3-b", line, francis, 3},
				{"shared-l2", sharedLine, shared, 2}, {"shared-l3", sharedLine, shared, 3},
			}
			facts := map[string]CandidateFacts{}
			labels := map[string]string{}
			for _, c := range candidates {
				id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(c.label)).String()
				labels[id] = c.label
				f := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: id, RequirementNo: "REQ-SAMPLE", Title: c.label, SpaceID: uuid.NewString(), BusinessID: c.business, ExecutionPDID: c.pd, SnapshotIDs: []string{uuid.NewString()}}, Revision: 1, Grade: c.grade, State: "eligible", PDCompletedAt: cutoff.Add(-time.Hour), EligibleFromRunDate: "2027-11-05", SourceTaskIDs: []string{uuid.NewString()}}
				facts[id] = f
				if err := store.Transaction(ctx, func(bound *Store) error { return bound.persistCandidate(ctx, f, cutoff.Add(-30*time.Minute)) }); err != nil {
					t.Fatal(err)
				}
			}
			if count, err := store.FreezeRun(ctx, run.ID, "sampling-review", lease.FencingToken); err != nil || count != len(candidates) {
				t.Fatalf("freeze=%d want=%d err=%v", count, len(candidates), err)
			}
			if err := store.SampleRun(ctx, run.ID, "sampling-review", lease.FencingToken); err != nil {
				t.Fatal(err)
			}
			type decision struct {
				ID, RequirementID, Mode  string
				Role                     Role
				FrozenFacts, GroupCounts json.RawMessage
			}
			var before []decision
			read := func() []decision {
				var rows []decision
				if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&rows).Error; err != nil {
					t.Fatal(err)
				}
				return rows
			}
			before = read()
			if len(before) != 2*len(candidates) {
				t.Fatalf("missing role decisions: %d", len(before))
			}
			actual := map[string]int{}
			sharedShortfall := 0
			seenGroups := map[string]bool{}
			for _, row := range before {
				if row.Role != Leader {
					continue
				}
				f := facts[row.RequirementID]
				var g Group
				if err := json.Unmarshal(row.GroupCounts, &g); err != nil {
					t.Fatal(err)
				}
				expectedN, expectedD, percent := 5, 2, 20
				if f.Grade == 3 {
					expectedN, expectedD, percent = 2, 1, 30
				}
				if f.BusinessID == sharedLine {
					expectedN, expectedD = 1, 1
				}
				if g.Business != f.BusinessID || g.Grade != f.Grade || g.Population != expectedN || g.DistinctPDs != expectedD || g.Percent != percent || g.Requested != 1 || g.Capacity != 1 || g.PDShortfall != 0 {
					t.Fatalf("bad accounting: %+v", g)
				}
				key := fmt.Sprintf("%s/%d", f.BusinessID, f.Grade)
				if !seenGroups[key] {
					seenGroups[key] = true
					if f.BusinessID == sharedLine {
						sharedShortfall += g.SharedPDShortfall
					}
				}
				if row.Mode == "random" {
					actual[f.BusinessID]++
					if f.BusinessID == line {
						if f.Grade == 2 && f.ExecutionPDID != alice || f.Grade == 3 && f.ExecutionPDID != francis {
							t.Fatal("maximum matching lost feasible quota")
						}
						if g.Actual != 1 || g.SharedPDShortfall != 0 {
							t.Fatalf("bad main-line actual: %+v", g)
						}
						if f.Grade == 3 {
							observedRequirements[labels[row.RequirementID]] = true
						}
					} else {
						observedGrades[f.Grade] = true
					}
				}
				if g.Actual+g.SharedPDShortfall != g.Capacity {
					t.Fatal("missing shared PD shortage")
				}
			}
			if actual[line] != 2 || actual[sharedLine] != 1 || sharedShortfall != 1 {
				t.Fatalf("actual=%v shared shortage=%d", actual, sharedShortfall)
			}
			var frozenRun Run
			if err := tx.Take(&frozenRun, "id=?", run.ID).Error; err != nil {
				t.Fatal(err)
			}
			var state struct {
				Seed int64 `json:"seed"`
			}
			if err := json.Unmarshal(frozenRun.RandomState, &state); err != nil || state.Seed != seed || frozenRun.AlgorithmVersion != AlgorithmVersion {
				t.Fatalf("unrecoverable random state: %+v %v", state, err)
			}
			// A later grade edit cannot change already committed choices or accounting.
			changedID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("francis-l2-a")).String()
			changed := facts[changedID]
			changed.Grade = 4
			changed.Revision++
			if err := store.Transaction(ctx, func(bound *Store) error { return bound.persistCandidate(ctx, changed, cutoff.Add(time.Second)) }); err != nil {
				t.Fatal(err)
			}
			if err := NewStore(tx).SampleRun(ctx, run.ID, "sampling-review", lease.FencingToken); err != nil {
				t.Fatal(err)
			}
			if after := read(); !reflect.DeepEqual(before, after) {
				t.Fatal("replay rewrote decision IDs, facts, modes or accounting")
			}
			var recovered Run
			if err := tx.Take(&recovered, "id=?", run.ID).Error; err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(frozenRun.RandomState, recovered.RandomState) || frozenRun.AlgorithmVersion != recovered.AlgorithmVersion || !reflect.DeepEqual(frozenRun.ConfigSnapshot, recovered.ConfigSnapshot) {
				t.Fatal("replay changed frozen run provenance")
			}
		})
	}
	if len(observedGrades) != 2 {
		t.Fatalf("fixed grade priority across seeds: %v", observedGrades)
	}
	if len(observedRequirements) != 2 {
		t.Fatalf("fixed requirement within PD/grade: %v", observedRequirements)
	}
}
