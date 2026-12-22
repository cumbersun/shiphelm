// Package productacceptance implements independent product acceptance review rules.
package productacceptance

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/rand"
	"sort"
)

// AlgorithmVersion must remain available for replay of persisted batches.
const AlgorithmVersion = "pd-grade-matching-v1"

type Role string

const (
	Owner  Role = "owner"
	Leader Role = "leader"
)

// Candidate contains only validated, frozen eligibility facts.
type Candidate struct {
	ID, Business, PD string
	Grade            int
}
type Selection struct {
	Candidate
	Mandatory bool
}
type Group struct {
	Percent                                                                              int
	Business                                                                             string
	Grade                                                                                int
	Mandatory                                                                            bool
	Population, DistinctPDs, Requested, Capacity, Actual, PDShortfall, SharedPDShortfall int
}
type Sampling struct {
	Algorithm string
	Selected  []Selection
	Groups    []Group
}

// Sample computes a maximal capacitated matching independently for each business
// and role. The caller persists seed, version and frozen candidates before use.
// It must persist the result atomically; this function performs no publication.
func Sample(pool []Candidate, role Role, seed int64) (Sampling, error) {
	out := Sampling{Algorithm: AlgorithmVersion}
	if role != Owner && role != Leader {
		return out, fmt.Errorf("unsupported review role %q", role)
	}
	seen := map[string]bool{}
	businesses := map[string][]Candidate{}
	for _, c := range pool {
		if c.ID == "" || c.Business == "" || c.PD == "" || c.Grade < 1 || c.Grade > 4 || seen[c.ID] {
			return out, fmt.Errorf("invalid or duplicate candidate %q", c.ID)
		}
		seen[c.ID] = true
		businesses[c.Business] = append(businesses[c.Business], c)
	}
	names := make([]string, 0, len(businesses))
	for b := range businesses {
		names = append(names, b)
	}
	sort.Strings(names)
	for _, b := range names {
		// Independent streams prevent another business or role consuming draw state.
		h := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s\x00%s", AlgorithmVersion, seed, role, b)))
		rng := rand.New(rand.NewSource(int64(binary.BigEndian.Uint64(h[:8]))))
		byGrade := map[int][]Candidate{}
		for _, c := range businesses[b] {
			if c.Grade > 1 {
				byGrade[c.Grade] = append(byGrade[c.Grade], c)
			}
		}
		caps := map[int]int{}
		options := map[string]map[int][]Candidate{}
		indices := map[int]int{}
		for grade := 2; grade <= 4; grade++ {
			cs := byGrade[grade]
			if len(cs) == 0 {
				continue
			}
			sort.Slice(cs, func(i, j int) bool { return cs[i].ID < cs[j].ID })
			mandatory := grade == 4 || role == Owner && grade == 3
			pdset := map[string]bool{}
			for _, c := range cs {
				pdset[c.PD] = true
			}
			g := Group{Business: b, Grade: grade, Mandatory: mandatory, Population: len(cs), DistinctPDs: len(pdset)}
			if mandatory {
				g.Percent = 100
				g.Requested = len(cs)
				g.Capacity = len(cs)
				g.Actual = len(cs)
				for _, c := range cs {
					out.Selected = append(out.Selected, Selection{c, true})
				}
			} else {
				percent := 30
				if role == Leader && grade == 2 {
					percent = 20
				}
				g.Percent = percent
				g.Requested = int((int64(len(cs))*int64(percent) + 50) / 100)
				if g.Requested == 0 {
					g.Requested = 1
				}
				g.Capacity = min(g.Requested, len(pdset))
				g.PDShortfall = g.Requested - g.Capacity
				caps[grade] = g.Capacity
				for _, c := range cs {
					if options[c.PD] == nil {
						options[c.PD] = map[int][]Candidate{}
					}
					options[c.PD][grade] = append(options[c.PD][grade], c)
				}
			}
			indices[grade] = len(out.Groups)
			out.Groups = append(out.Groups, g)
		}
		pds := make([]string, 0, len(options))
		for pd := range options {
			pds = append(pds, pd)
		}
		sort.Strings(pds)
		rng.Shuffle(len(pds), func(i, j int) { pds[i], pds[j] = pds[j], pds[i] })
		edges := map[string][]int{}
		for _, pd := range pds {
			for grade := 2; grade <= 4; grade++ {
				if len(options[pd][grade]) > 0 {
					edges[pd] = append(edges[pd], grade)
				}
			}
			rng.Shuffle(len(edges[pd]), func(i, j int) { edges[pd][i], edges[pd][j] = edges[pd][j], edges[pd][i] })
		}
		assigned := map[int][]string{}
		// Augmenting paths can move an earlier PD to another grade. Random greedy
		// selection without these paths can leave feasible quota unused.
		var augment func(string, map[string]bool, map[int]bool) bool
		augment = func(pd string, visitedPD map[string]bool, visitedGrade map[int]bool) bool {
			if visitedPD[pd] {
				return false
			}
			visitedPD[pd] = true
			for _, grade := range edges[pd] {
				if visitedGrade[grade] {
					continue
				}
				visitedGrade[grade] = true
				if len(assigned[grade]) < caps[grade] {
					assigned[grade] = append(assigned[grade], pd)
					return true
				}
				for i, old := range assigned[grade] {
					if augment(old, visitedPD, visitedGrade) {
						assigned[grade][i] = pd
						return true
					}
				}
			}
			return false
		}
		for _, pd := range pds {
			augment(pd, map[string]bool{}, map[int]bool{})
		}
		for grade := 2; grade <= 4; grade++ {
			if _, ok := caps[grade]; !ok {
				continue
			}
			members := assigned[grade]
			sort.Strings(members)
			for _, pd := range members {
				cs := options[pd][grade]
				out.Selected = append(out.Selected, Selection{cs[rng.Intn(len(cs))], false})
			}
			g := &out.Groups[indices[grade]]
			g.Actual = len(members)
			g.SharedPDShortfall = g.Capacity - g.Actual
		}
	}
	sort.Slice(out.Selected, func(i, j int) bool { return out.Selected[i].ID < out.Selected[j].ID })
	return out, nil
}
