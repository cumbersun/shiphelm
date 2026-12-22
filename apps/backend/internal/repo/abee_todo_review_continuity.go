package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// An unchanged action has already served its recognition buffer. A later full
// independent review can renew its evidence without restarting that clock.
// Only SubmitReviewedRun writes these receipts, atomically with the rebind.
type abeeTodoReviewContinuity struct {
	ItemID        string    `json:"item_id"`
	PreviousRunID string    `json:"previous_run_id"`
	SourceItemKey string    `json:"source_item_key"`
	SourceVersion string    `json:"source_version"`
	RecognizedAt  time.Time `json:"recognized_at"`
	CreateAfter   time.Time `json:"create_after"`
	ActionDigest  string    `json:"action_digest"`
}

func abeeTodoActionDigest(item AbeeTodoItem) string {
	// Exclude review/verification clocks and mutable remote delivery state.
	if item.DueAt != nil {
		at := item.DueAt.UTC()
		item.DueAt = &at
	}
	return abeeTodoActionDigestRaw(item)
}

func abeeTodoActionDigestRaw(item AbeeTodoItem) string {
	var owners []string
	if len(item.OwnerIDs()) > 1 {
		owners = item.OwnerIDs()
	}
	raw, _ := json.Marshal(struct {
		Environment, AppID, ChatID, RunKind, Campaign, Source, Version, Key, Summary, Description, Assignee, ObjectType, ObjectID, ObjectReference, DueDate string
		Generation                                                                                                                                          int
		DueAt                                                                                                                                               *time.Time
		Owners                                                                                                                                              []string `json:"Owners,omitempty"`
	}{item.Environment, item.AppID, item.ChatID, item.RunKind, item.DebugRunID, item.SourceMessageID, item.SourceVersion, item.SourceItemKey, item.Summary, item.Description, item.AssigneeOpenID, item.ObjectType, item.ObjectID, item.ObjectReference, item.DueDate, item.MembershipGeneration, item.DueAt, owners})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func abeeTodoReadContinuity(raw string) ([]abeeTodoReviewContinuity, error) {
	var p struct {
		Receipts []abeeTodoReviewContinuity `json:"review_continuity"`
	}
	if raw == "" {
		return nil, nil
	}
	err := json.Unmarshal([]byte(raw), &p)
	return p.Receipts, err
}

// AbeeTodoReviewMatchesItem validates the original recognition clock against
// the current reviewed run. It grants no permission to skip current evidence,
// membership, source freshness, resource, or remote-creation gates.
func AbeeTodoReviewMatchesItem(run AbeeTodoRun, item AbeeTodoItem) bool {
	if run.ReviewedAt.Equal(item.RecognizedAt) {
		return true
	}
	if run.SourceEditMessageID != "" || run.ID == "" || item.ID == "" || run.ID != item.RunID || run.Environment != item.Environment || run.AppID != item.AppID || run.ChatID != item.ChatID || run.MembershipGeneration != item.MembershipGeneration || run.RunKind != item.RunKind || run.DebugRunID != item.DebugRunID || run.SubmittedAt == nil || run.ReviewDisposition != "ready" || run.ReviewDigest == "" || !run.ReviewedAt.After(item.RecognizedAt) {
		return false
	}
	receipts, err := abeeTodoReadContinuity(run.ResourcePartition)
	if err != nil {
		return false
	}
	matches := 0
	for _, r := range receipts {
		if r.ItemID != item.ID {
			continue
		}
		if r.PreviousRunID == "" || r.PreviousRunID == run.ID || r.SourceItemKey != item.SourceItemKey || r.SourceVersion != item.SourceVersion || !r.RecognizedAt.Equal(item.RecognizedAt) || !r.CreateAfter.Equal(item.CreateAfter) || !r.CreateAfter.After(r.RecognizedAt) || !abeeTodoContinuityDigestMatches(r.ActionDigest, item) {
			return false
		}
		matches++
	}
	return matches == 1
}

// Legacy receipts used the RFC3339 offset emitted by the Taipei deadline
// parser. Match that same instant too; all action fields remain hash-bound.
func abeeTodoContinuityDigestMatches(want string, item AbeeTodoItem) bool {
	if want == abeeTodoActionDigest(item) {
		return true
	}
	if item.DueAt == nil {
		return false
	}
	at := item.DueAt.In(time.FixedZone("Asia/Taipei", 8*60*60))
	item.DueAt = &at
	return want == abeeTodoActionDigestRaw(item)
}
