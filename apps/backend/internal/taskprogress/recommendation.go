package taskprogress

import (
	"cmp"
	"slices"
	"time"
)

// The repository supplies the complete, permission-filtered current assignee
// set with VALID actionable results. These are the minimal comparison inputs.
type RecommendationCandidate struct {
	ObjectType string
	ObjectID   string
	IsOnline   bool
	Urgency    string
	Priority   string
	DeadlineAt *time.Time
	CreatedAt  time.Time
}

func (c RecommendationCandidate) Key() string { return c.ObjectType + ":" + c.ObjectID }

type Recommendation struct {
	Ranks             map[string]int
	Version           string
	InvalidCandidates int
}

func Recommend(userID string, scope []string, candidates []RecommendationCandidate) Recommendation {
	result := Recommendation{Ranks: map[string]int{}}
	eligible := make([]RecommendationCandidate, 0, len(candidates))
	for _, c := range candidates {
		if (c.ObjectType != "task" && c.ObjectType != "bug") || c.ObjectID == "" || c.CreatedAt.IsZero() ||
			(c.Urgency != "RED" && c.Urgency != "YELLOW") || (c.Priority != "P0" && c.Priority != "P1" && c.Priority != "P2" && c.Priority != "P3" && c.Priority != "P4") {
			result.InvalidCandidates++
			continue
		}
		c.IsOnline = c.ObjectType == "bug" && c.IsOnline
		c.CreatedAt = c.CreatedAt.UTC()
		if c.DeadlineAt != nil {
			utc := c.DeadlineAt.UTC()
			c.DeadlineAt = &utc
		}
		eligible = append(eligible, c)
	}
	slices.SortFunc(eligible, compareRecommendation)
	seen := map[string]bool{}
	unique := make([]RecommendationCandidate, 0, len(eligible))
	for _, c := range eligible {
		if seen[c.Key()] {
			continue
		}
		seen[c.Key()] = true
		unique = append(unique, c)
		if len(unique) <= 10 {
			result.Ranks[c.Key()] = len(unique)
		}
	}
	normalizedScope := slices.Clone(scope)
	slices.Sort(normalizedScope)
	normalizedScope = slices.Compact(normalizedScope)
	result.Version = bugJSONHash(struct {
		Rule, User string
		Scope      []string
		Candidates []RecommendationCandidate
	}{"req5908-v1", userID, normalizedScope, unique})
	return result
}

func compareRecommendation(a, b RecommendationCandidate) int {
	if a.IsOnline != b.IsOnline {
		if a.IsOnline {
			return -1
		}
		return 1
	}
	for _, pair := range [][2]string{{a.Urgency, b.Urgency}, {a.Priority, b.Priority}} {
		if order := cmp.Compare(pair[0], pair[1]); order != 0 {
			return order
		}
	}
	if (a.DeadlineAt == nil) != (b.DeadlineAt == nil) {
		if a.DeadlineAt != nil {
			return -1
		}
		return 1
	}
	if a.DeadlineAt != nil {
		if order := a.DeadlineAt.Compare(*b.DeadlineAt); order != 0 {
			return order
		}
	}
	if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
		return order
	}
	if a.ObjectType != b.ObjectType {
		if a.ObjectType == "task" {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.ObjectID, b.ObjectID)
}

func TaskRecommendationDeadline(plannedEnd *time.Time) *time.Time {
	if plannedEnd == nil {
		return nil
	}
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	day := plannedEnd.In(zone)
	deadline := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, zone).UTC()
	return &deadline
}
