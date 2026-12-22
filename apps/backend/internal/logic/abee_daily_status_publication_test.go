package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

func dailyStatusPublicationFixture(t *testing.T) ([]byte, []repo.AbeeDailyDisplayFact, []repo.AbeeDailyObjectFact) {
	t.Helper()
	end := time.Date(2026, 10, 30, 6, 0, 0, 0, abeeDailyZone)
	base, err := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{ChatID: "oc_group", LocalDate: end, WindowStart: end.Add(-10 * time.Minute), WindowEnd: end})
	if err != nil {
		t.Fatal(err)
	}
	facts := []repo.AbeeDailyDisplayFact{
		{Key: "release", Category: "plan", Title: "需求列表导出发布", Conclusion: "11月8日独立发布。", Reference: "REQ-A", SourceMessageIDs: []string{"om_scope"}, SyncedAt: end.Add(-time.Minute)},
		{Key: "scope", Category: "important_change", Title: "需求列表导出范围", Conclusion: "只导出当前筛选结果，隐藏字段不导出。", Reference: "REQ-A", SourceMessageIDs: []string{"om_scope"}, SyncedAt: end.Add(-time.Minute)},
		{Key: "mobile", Category: "important_change", Title: "Bug列表导出范围", Conclusion: "移动端只查看。", Reference: "REQ-B", SourceMessageIDs: []string{"om_scope"}, SyncedAt: end.Add(-time.Minute)},
	}
	objects := []repo.AbeeDailyObjectFact{
		{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_scope", ObjectType: "requirement", ObjectID: "object-a", Reference: "REQ-A"}, Outcome: "verified", Status: "IN_PROGRESS", CheckedAt: end},
		{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_scope", ObjectType: "requirement", ObjectID: "object-b", Reference: "REQ-B"}, Outcome: "verified", Status: "IN_PROGRESS", CheckedAt: end},
	}
	return base, facts, objects
}

func TestDailyStatusPublicationSeparatesBusinessTransitionsFromCheckNoise(t *testing.T) {
	for _, tc := range []struct {
		name, oldOutcome, oldStatus, currentStatus string
		wantCard                                   bool
	}{
		{"initial", "", "", "in_progress", false},
		{"unchanged", "verified", "in_progress", "in_progress", false},
		{"lookup-recovery", "unverified", "", "in_progress", false},
		{"reopened", "verified", "completed", "in_progress", true},
		{"terminal", "verified", "in_progress", "completed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ref, job := dailyObjectFixture(t)
			job.WindowStart = time.Now().Add(-10 * time.Minute)
			job.WindowEnd = job.WindowStart.Add(10 * time.Minute)
			s.read = func(context.Context, larkabee.UserIdentity, repo.AbeeDailyObjectReference) (string, error) {
				return tc.currentStatus, nil
			}
			if tc.oldOutcome != "" {
				s.history = dailyObjectHistoryFake{history: repo.AbeeDailyObjectHistory{Facts: []repo.AbeeDailyObjectFact{{AbeeDailyObjectReference: ref, Outcome: tc.oldOutcome, Status: tc.oldStatus, CheckedAt: time.Now().Add(-time.Hour)}}}}
			}
			snapshot, delta, err := s.prepare(context.Background(), job, []repo.AbeeDailyObjectReference{ref})
			if err != nil {
				t.Fatal(err)
			}
			// The immutable persisted snapshot must not confer publication rights.
			var stored []repo.AbeeDailyObjectFact
			if err := json.Unmarshal(snapshot, &stored); err != nil {
				t.Fatal(err)
			}
			if stored[0].BusinessStateChanged || strings.Contains(string(snapshot), "BusinessStateChanged") {
				t.Fatal("runtime eligibility leaked into stored JSON")
			}
			for _, discussion := range []bool{false, true} {
				live, err := dailyObjectPublicationFacts(snapshot, delta, discussion)
				if err != nil {
					t.Fatal(err)
				}
				base, err := newAbeeDailyFactsCard(job)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := composeAbeeDailyFactsCard(base, nil, nil, nil, live)
				if err != nil || (len(raw) > 0) != tc.wantCard {
					t.Fatalf("discussion=%v got %s err=%v", discussion, raw, err)
				}
			}
		})
	}
}

func TestDailyStatusCurrentCandidateKeepsUnknownAndTerminalConflict(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	f := facts[0]
	f.Category, f.Conclusion = "todo", "群内反馈仍未完成，需确认平台状态。"
	for _, outcome := range []string{"verified", "unverified"} {
		object := objects[0]
		object.Outcome, object.Status = outcome, "completed"
		if outcome == "unverified" {
			object.Status = ""
		}
		raw, err := composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{f}, nil, nil, []repo.AbeeDailyObjectFact{object})
		if err != nil || !strings.Contains(string(raw), "群内反馈仍未完成") || !strings.Contains(string(raw), "当前平台") {
			t.Fatalf("current conflict lost: %s %v", raw, err)
		}
		if outcome == "unverified" && !strings.Contains(string(raw), "未核实（不可推断当前状态）") {
			t.Fatal("failed current check hidden")
		}
	}
}

func TestDailyStatusAmbiguousReferenceNeverChoosesOneObject(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	objects[1].Reference = objects[0].Reference
	raw, err := composeAbeeDailyFactsCard(base, facts[:1], nil, nil, objects)
	if err != nil || !strings.Contains(string(raw), "对象不唯一，状态未核实") || strings.Contains(string(raw), "Codrive 已核实") {
		t.Fatalf("ambiguous current object check hidden or guessed: %s %v", raw, err)
	}
}

func TestDailyStatusSharedObjectKeepsThreeBusinessFactsFlat(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	raw, err := composeAbeeDailyFactsCard(base, facts, nil, nil, objects)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(raw, &card); err != nil {
		t.Fatal(err)
	}
	body := card.Elements[0].Text.Content
	if strings.Count(body, "· **") != 3 || strings.Contains(body, "【") || strings.Count(body, "当前平台：") != 2 {
		t.Fatalf("checked state inflated three independent business facts into duplicate rows: %s", body)
	}
}

func TestDailyStatusShortCodeAndOriginalURLKeepSameTypedObject(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	ids := []string{"aadde7f3-3e1e-475d-b7b7-646f13487e15", "7b333521-2dc4-44c1-8610-4c1606705c03"}
	for i := range objects {
		objects[i].ObjectID = ids[i]
		objects[i].Reference = "https://codrive.example/project-space/requirements/" + ids[i]
	}
	for i := range facts {
		id := ids[0]
		if i == 2 {
			id = ids[1]
		}
		facts[i].ObjectURL = "https://codrive.example/project-space/requirements-v2?spaceId=space&previewRequirementId=" + id
	}
	raw, err := composeAbeeDailyFactsCard(base, facts, nil, nil, objects)
	if err != nil || strings.Count(string(raw), "当前平台：") != 2 {
		t.Fatalf("same verified objects lost through code/URL alias: %s %v", raw, err)
	}
	objects[0].SourceMessageID = "om_other"
	objects = objects[:1]
	raw, err = composeAbeeDailyFactsCard(base, facts[:1], nil, nil, objects)
	if err != nil || strings.Contains(string(raw), "当前平台：") {
		t.Fatalf("another author's source attached through URL: %s %v", raw, err)
	}
}

func TestDailyStatusUnrelatedSnapshotDoesNotBecomeNewDiscussion(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	old := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_old", ObjectType: "requirement", ObjectID: "old-object", Reference: "REQ-OLD"}, Outcome: "unverified", CheckedAt: objects[0].CheckedAt}
	objects = append(objects, old)
	raw, err := composeAbeeDailyFactsCard(base, facts[:1], nil, nil, objects)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "REQ-OLD") || strings.Contains(string(raw), "未核实（不可推断当前状态）") {
		t.Fatalf("unrelated lookup failure became a business fact: %s", raw)
	}
	raw, err = composeAbeeDailyFactsCard(base, nil, nil, nil, []repo.AbeeDailyObjectFact{objects[0]})
	if err != nil || len(raw) != 0 {
		t.Fatalf("first observation created an empty-window card: %s %v", raw, err)
	}
}

func TestDailyStatusSameObjectMultipleSourcesNotAmbiguous(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	f := facts[0]
	f.ObjectType = "requirement"
	f.ObjectID = objects[0].ObjectID
	f.SourceMessageIDs = []string{"om_scope", "om_follow"}
	second := objects[0]
	second.SourceMessageID = "om_follow"
	second.CheckedAt = second.CheckedAt.Add(time.Minute)
	second.BusinessStateChanged = true
	for _, checks := range [][]repo.AbeeDailyObjectFact{{objects[0], second}, {second, objects[0]}} {
		raw, err := composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{f}, nil, nil, checks)
		if err != nil || strings.Contains(string(raw), "对象不唯一") || strings.Count(string(raw), "当前平台：") != 1 || !strings.Contains(string(raw), "Codrive 已核实") || !strings.Contains(string(raw), "10-30 06:01") {
			t.Fatalf("same typed object miscounted or stale timestamp chosen: %s %v", raw, err)
		}
		if strings.Count(string(raw), "· **") != 1 {
			t.Fatalf("alternate evidence leaked as standalone state: %s", raw)
		}
	}
}
func TestDailyStatusSameObjectConflictingChecksRemainUnverified(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	f := facts[0]
	f.ObjectType = "requirement"
	f.ObjectID = objects[0].ObjectID
	f.SourceMessageIDs = []string{"om_scope", "om_follow"}
	for _, outcome := range []string{"verified", "unverified", "source_invalid"} {
		second := objects[0]
		second.SourceMessageID = "om_follow"
		second.Outcome = outcome
		second.Status = "completed"
		second.CheckedAt = second.CheckedAt.Add(time.Minute)
		second.BusinessStateChanged = true
		raw, err := composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{f}, nil, nil, []repo.AbeeDailyObjectFact{objects[0], second})
		if err != nil || !strings.Contains(string(raw), "核实结果不一致，状态未核实") || strings.Contains(string(raw), "Codrive 已核实") || strings.Contains(string(raw), "对象不唯一") {
			t.Fatalf("conflicting checks selected or mislabeled: %s %v", raw, err)
		}
	}
}
func TestDailyStatusDifferentObjectTypesNeverCoalesce(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	f := facts[0]
	second := objects[0]
	second.ObjectType = "work_item"
	raw, err := composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{f}, nil, nil, []repo.AbeeDailyObjectFact{objects[0], second})
	if err != nil || !strings.Contains(string(raw), "对象不唯一，状态未核实") || strings.Contains(string(raw), "Codrive 已核实") {
		t.Fatalf("same ID different type was merged: %s %v", raw, err)
	}
}

func TestDailyStatusCoalescedUsedObjectDoesNotLeakOtherEvidence(t *testing.T) {
	base, facts, objects := dailyStatusPublicationFixture(t)
	f := facts[0]
	f.ObjectType = "requirement"
	f.ObjectID = objects[0].ObjectID
	f.SourceMessageIDs = []string{"om_scope", "om_follow"}
	first := f
	first.Key = "earlier"
	first.Title = "同对象范围补充"
	first.Conclusion = "只导出筛选结果。"
	first.SourceMessageIDs = []string{"om_follow"}
	second := objects[0]
	second.SourceMessageID = "om_follow"
	second.CheckedAt = second.CheckedAt.Add(time.Minute)
	objects[0].BusinessStateChanged = true
	raw, err := composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{first, f}, nil, nil, []repo.AbeeDailyObjectFact{objects[0], second})
	if err != nil || strings.Count(string(raw), "· **") != 2 || strings.Count(string(raw), "当前平台：") != 1 || strings.Contains(string(raw), "对象不唯一") {
		t.Fatalf("used object left duplicate evidence row: %s %v", raw, err)
	}
}
