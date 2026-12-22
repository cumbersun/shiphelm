package repo

import (
	"testing"
	"time"
)

func TestTodoContinuityDigestUsesDeadlineInstantNotDatabaseTimezone(t *testing.T) {
	utc := time.Date(2026, 11, 5, 8, 0, 0, 123000, time.UTC)
	taipei := utc.In(time.FixedZone("Asia/Taipei", 8*3600))
	a := AbeeTodoItem{Environment: "test", AppID: "app", ChatID: "oc_group", SourceMessageID: "om_c", DueAt: &utc, DueDate: "2026-11-05"}
	b := a
	b.DueAt = &taipei
	if abeeTodoActionDigest(a) != abeeTodoActionDigest(b) {
		t.Fatal("database readback timezone invalidated the same reviewed deadline")
	}
	later := utc.Add(time.Second)
	b.DueAt = &later
	if abeeTodoActionDigest(a) == abeeTodoActionDigest(b) {
		t.Fatal("different deadline accepted")
	}
}

func TestTodoContinuityLegacyReceiptPreservesAllActionFields(t *testing.T) {
	at := time.Date(2026, 11, 5, 16, 0, 0, 0, time.FixedZone("Taipei", 28800))
	old := AbeeTodoItem{DueAt: &at, Summary: "C", AssigneeOpenID: "ou_owner", SourceVersion: "v1"}
	digest := abeeTodoActionDigestRaw(old)
	utc := at.UTC()
	current := old
	current.DueAt = &utc
	if !abeeTodoContinuityDigestMatches(digest, current) {
		t.Fatal("legacy receipt rejected after timezone conversion")
	}
	for _, change := range []func(*AbeeTodoItem){func(i *AbeeTodoItem) { i.Summary = "changed" }, func(i *AbeeTodoItem) { i.AssigneeOpenID = "ou_other" }, func(i *AbeeTodoItem) { i.SourceVersion = "v2" }, func(i *AbeeTodoItem) { later := utc.Add(time.Hour); i.DueAt = &later }} {
		invalid := current
		change(&invalid)
		if abeeTodoContinuityDigestMatches(digest, invalid) {
			t.Fatal("changed action accepted by legacy compatibility")
		}
	}
}
