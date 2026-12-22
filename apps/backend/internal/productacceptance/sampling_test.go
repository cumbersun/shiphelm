package productacceptance

import (
	"fmt"
	"reflect"
	"testing"
)

func TestSamplingMaximumAndReplay(t *testing.T) {
	// L2 has five requirements (quota 1); L3 has one (quota 1).
	pool := []Candidate{{"l3", "line", "francis", 3}}
	for i := 0; i < 5; i++ {
		pd := "francis"
		if i == 4 {
			pd = "alice"
		}
		pool = append(pool, Candidate{fmt.Sprint(i), "line", pd, 2})
	}
	for seed := int64(0); seed < 100; seed++ {
		got, err := Sample(pool, Leader, seed)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Selected) != 2 {
			t.Fatalf("seed %d: %+v", seed, got)
		}
		if !reflect.DeepEqual(got, mustSample(t, pool, Leader, seed)) {
			t.Fatal("replay changed")
		}
		for _, s := range got.Selected {
			if s.Grade == 2 && s.PD != "alice" {
				t.Fatal("greedy allocation lost maximum")
			}
		}
	}
}
func mustSample(t *testing.T, p []Candidate, r Role, seed int64) Sampling {
	t.Helper()
	s, e := Sample(p, r, seed)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestSamplingMandatoryAndRoleIsolation(t *testing.T) {
	p := []Candidate{{"a", "line", "pd", 3}, {"b", "line", "pd", 3}, {"c", "line", "pd", 2}, {"d", "other", "pd", 2}, {"e", "line", "pd", 1}}
	got := mustSample(t, p, Owner, 7)
	if len(got.Selected) != 4 {
		t.Fatalf("mandatory must not consume random PD slot: %+v", got)
	}
	rev := append([]Candidate(nil), p...)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	if !reflect.DeepEqual(got, mustSample(t, rev, Owner, 7)) {
		t.Fatal("input ordering changed result")
	}
}
func TestSamplingRejectsInvalidPool(t *testing.T) {
	for _, p := range [][]Candidate{{{"a", "line", "", 2}}, {{"a", "line", "pd", 5}}, {{"a", "line", "pd", 2}, {"a", "line", "pd", 2}}} {
		if _, err := Sample(p, Owner, 1); err == nil {
			t.Fatalf("accepted invalid pool %+v", p)
		}
	}
	if _, err := Sample(nil, Role("invalid"), 1); err == nil {
		t.Fatal("accepted invalid role")
	}
}
func TestSamplingRoundingAndPDShortfall(t *testing.T) {
	p := make([]Candidate, 15)
	for i := range p {
		p[i] = Candidate{fmt.Sprint(i), "line", "one-pd", 2}
	}
	got := mustSample(t, p, Owner, 1)
	if len(got.Groups) != 1 || got.Groups[0].Requested != 5 || got.Groups[0].Capacity != 1 || got.Groups[0].Actual != 1 || got.Groups[0].PDShortfall != 4 {
		t.Fatalf("incorrect round/cap: %+v", got)
	}
}
func TestSamplingUniformWithinPDGrade(t *testing.T) {
	p := []Candidate{{"a", "line", "pd", 2}, {"b", "line", "pd", 2}, {"c", "line", "pd", 2}}
	count := map[string]int{}
	for seed := int64(0); seed < 3000; seed++ {
		s := mustSample(t, p, Leader, seed)
		count[s.Selected[0].ID]++
	}
	for _, id := range []string{"a", "b", "c"} {
		if count[id] < 850 || count[id] > 1150 {
			t.Fatalf("biased draw: %v", count)
		}
	}
}

// Enumerate every membership graph for four PDs and two random grades and
// compare with exhaustive allocation, independently of the matching algorithm.
func TestSamplingMatchesExhaustiveOptimum(t *testing.T) {
	for variant := 0; variant < 256*3; variant++ {
		mask := variant % 256
		copies := []int{1, 3, 5}[variant/256]
		var pool []Candidate
		for pd := 0; pd < 4; pd++ {
			for g := 0; g < 2; g++ {
				if mask&(1<<(pd*2+g)) != 0 {
					for copy := 0; copy < copies; copy++ {
						pool = append(pool, Candidate{fmt.Sprintf("%d-%d-%d", pd, g, copy), "line", fmt.Sprint(pd), g + 2})
					}
				}
			}
		}
		caps := [2]int{}
		for g := 0; g < 2; g++ {
			n := 0
			for _, c := range pool {
				if c.Grade == g+2 {
					n++
				}
			}
			p := 20
			if g == 1 {
				p = 30
			}
			if n > 0 {
				caps[g] = max(1, (n*p+50)/100)
			}
		}
		best := 0
		var enumerate func(int, [2]int, int)
		enumerate = func(pd int, used [2]int, n int) {
			if pd == 4 {
				best = max(best, n)
				return
			}
			enumerate(pd+1, used, n)
			for g := 0; g < 2; g++ {
				if mask&(1<<(pd*2+g)) != 0 && used[g] < caps[g] {
					next := used
					next[g]++
					enumerate(pd+1, next, n+1)
				}
			}
		}
		enumerate(0, [2]int{}, 0)
		for seed := int64(0); seed < 10; seed++ {
			got := mustSample(t, pool, Leader, seed)
			assertSamplingMatchingValid(t, pool, got, caps)
			if len(got.Selected) != best {
				t.Fatalf("graph %08b seed %d got %d optimum %d", mask, seed, len(got.Selected), best)
			}
		}
	}
}

func TestSamplingSharedShortfallAndRandomGradeAllocation(t *testing.T) {
	pool := []Candidate{{"a", "line", "pd", 2}, {"b", "line", "pd", 3}}
	grades := map[int]bool{}
	for seed := int64(0); seed < 100; seed++ {
		got := mustSample(t, pool, Leader, seed)
		if len(got.Selected) != 1 {
			t.Fatal(got)
		}
		grades[got.Selected[0].Grade] = true
		shared := 0
		for _, g := range got.Groups {
			shared += g.SharedPDShortfall
			if g.PDShortfall != 0 {
				t.Fatal("wrong shortfall reason")
			}
		}
		if shared != 1 {
			t.Fatalf("missing shared-PD shortfall %+v", got)
		}
	}
	if len(grades) != 2 {
		t.Fatal("fixed grade priority")
	}
}
