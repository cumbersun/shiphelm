package productacceptance

import (
	"fmt"
	"reflect"
	"testing"
)

// Expected quantities are explicit examples from the acceptance policy, not
// another implementation of its percentage/rounding calculation.
func TestSamplingPolicyQuantities(t *testing.T) {
	for _, tc := range []struct {
		name                                                           string
		role                                                           Role
		grade, n, pds, percent, requested, capacity, actual, shortfall int
		mandatory                                                      bool
	}{
		{"L1 owner", Owner, 1, 10, 10, 0, 0, 0, 0, 0, false},
		{"L1 leader", Leader, 1, 10, 10, 0, 0, 0, 0, 0, false},
		{"empty", Owner, 2, 0, 0, 0, 0, 0, 0, 0, false},
		{"small owner", Owner, 2, 1, 1, 30, 1, 1, 1, 0, false},
		{"small leader", Leader, 2, 1, 1, 20, 1, 1, 1, 0, false},
		{"half rounds up owner", Owner, 2, 5, 5, 30, 2, 2, 2, 0, false},
		{"L2 owner", Owner, 2, 10, 10, 30, 3, 3, 3, 0, false},
		{"L2 leader", Leader, 2, 10, 10, 20, 2, 2, 2, 0, false},
		{"L3 leader", Leader, 3, 10, 10, 30, 3, 3, 3, 0, false},
		{"L3 owner mandatory", Owner, 3, 10, 1, 100, 10, 10, 10, 0, true},
		{"L4 owner mandatory", Owner, 4, 10, 1, 100, 10, 10, 10, 0, true},
		{"L4 leader mandatory", Leader, 4, 10, 1, 100, 10, 10, 10, 0, true},
		{"random cap", Owner, 2, 10, 2, 30, 3, 2, 2, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pool []Candidate
			for i := 0; i < tc.n; i++ {
				pool = append(pool, Candidate{ID: fmt.Sprint(i), Business: "line", PD: fmt.Sprint(i % tc.pds), Grade: tc.grade})
			}
			for seed := int64(0); seed < 16; seed++ {
				got := mustSample(t, pool, tc.role, seed)
				if len(got.Selected) != tc.actual {
					t.Fatalf("wrong selected quantity: %+v", got)
				}
				if tc.n == 0 || tc.grade == 1 {
					if len(got.Groups) != 0 {
						t.Fatal("non-participating pool generated group", got)
					}
					continue
				}
				want := Group{Percent: tc.percent, Business: "line", Grade: tc.grade, Mandatory: tc.mandatory, Population: tc.n, DistinctPDs: tc.pds, Requested: tc.requested, Capacity: tc.capacity, Actual: tc.actual, PDShortfall: tc.shortfall}
				if len(got.Groups) != 1 || got.Groups[0] != want {
					t.Fatalf("counts got=%+v want=%+v", got.Groups, want)
				}
				seen := map[string]bool{}
				for _, selected := range got.Selected {
					if selected.Mandatory != tc.mandatory {
						t.Fatal("wrong selection identity", selected)
					}
					if !tc.mandatory && seen[selected.PD] {
						t.Fatal("random PD quota exceeded", got)
					}
					seen[selected.PD] = true
				}
			}
		})
	}
}

func TestSamplingBusinessRoleAndMandatoryIsolation(t *testing.T) {
	pool := []Candidate{{"a", "line", "pd-a", 2}, {"b", "line", "pd-a", 2}, {"c", "line", "pd-b", 2}, {"d", "line", "pd-a", 3}, {"e", "line", "pd-c", 3}}
	extras := []Candidate{{"other-a", "other", "pd-a", 2}, {"other-b", "other", "pd-b", 3}, {"mandatory-a", "line", "pd-a", 4}, {"mandatory-b", "line", "pd-a", 4}, {"ignored", "line", "pd-a", 1}}
	for seed := int64(0); seed < 128; seed++ {
		for _, role := range []Role{Owner, Leader} {
			original := mustSample(t, pool, role, seed)
			combined := append(append([]Candidate(nil), pool...), extras...)
			for i, j := 0, len(combined)-1; i < j; i, j = i+1, j-1 {
				combined[i], combined[j] = combined[j], combined[i]
			}
			withExtras := mustSample(t, combined, role, seed)
			var selected []Selection
			for _, item := range withExtras.Selected {
				if item.Business == "line" && item.Grade < 4 {
					selected = append(selected, item)
				}
			}
			if !reflect.DeepEqual(original.Selected, selected) {
				t.Fatalf("other business/mandatory/L1/input order changed original allocation: seed=%d role=%s", seed, role)
			}
			// Calling the other role cannot consume a shared stream or quota.
			otherRole := Owner
			if role == Owner {
				otherRole = Leader
			}
			mustSample(t, combined, otherRole, seed)
			if !reflect.DeepEqual(original, mustSample(t, pool, role, seed)) {
				t.Fatal("other role changed replay")
			}
		}
	}
}

// Check validity independently from the existing exhaustive cardinality oracle:
// a maximum count alone would not catch duplicate PDs or invalid candidate IDs.
func assertSamplingMatchingValid(t *testing.T, pool []Candidate, got Sampling, caps [2]int) {
	t.Helper()
	byID := map[string]Candidate{}
	for _, c := range pool {
		byID[c.ID] = c
	}
	pds := map[string]bool{}
	ids := map[string]bool{}
	actual := [2]int{}
	for _, item := range got.Selected {
		if source, ok := byID[item.ID]; !ok || source != item.Candidate || item.Mandatory || pds[item.PD] || ids[item.ID] {
			t.Fatalf("invalid matching member: %+v", item)
		}
		pds[item.PD] = true
		ids[item.ID] = true
		actual[item.Grade-2]++
	}
	for g, n := range actual {
		if n > caps[g] {
			t.Fatalf("grade quota exceeded: %+v", got)
		}
	}
	sum := 0
	for _, g := range got.Groups {
		if g.Actual != actual[g.Grade-2] || g.PDShortfall != g.Requested-g.Capacity || g.SharedPDShortfall != g.Capacity-g.Actual || g.Requested != caps[g.Grade-2] {
			t.Fatalf("incorrect matching accounting: %+v", got)
		}
		sum += g.Actual
	}
	if sum != len(got.Selected) {
		t.Fatal("missing or repeated accounting group", got)
	}
}
