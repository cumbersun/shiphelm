package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type doneItemStoreFake struct {
	doneCompletionStoreFake
	fulfilled int
}

func (s *doneItemStoreFake) FulfillBeforeCreate(context.Context, repo.AbeeTodoDoneProof) (bool, error) {
	s.fulfilled++
	return true, nil
}
func TestAbeeTodoDoneItemChecksSourceBeforeFulfillment(t *testing.T) {
	now := time.Now().UTC()
	item := repo.AbeeTodoItem{ID: "item", SourceMessageID: "om", SourceVersion: "v1", Status: "PENDING", AssigneeOpenID: "ou_b"}
	reaction := larkopenapi.MessageReaction{ReactionID: "r", ActionTime: timeStringMillis(now.Add(-time.Minute))}
	reaction.Operator.OperatorID = "ou_b"
	reaction.Operator.OperatorType = "user"
	reaction.ReactionType.EmojiType = "DONE"
	canonical, _ := larkopenapi.CanonicalMessageReactions([]larkopenapi.MessageReaction{reaction})
	sum := sha256.Sum256(canonical)
	proof := repo.AbeeTodoDoneProof{Item: item, ReactionGeneration: 1, SnapshotVersion: hex.EncodeToString(sum[:])}
	for _, scenario := range []string{"valid", "edited-after-done", "read-failed", "removed", "ambiguous", "removed-at-api", "api-failure"} {
		t.Run(scenario, func(t *testing.T) {
			store := &doneItemStoreFake{}
			siblings := []repo.AbeeTodoItem{item}
			reactions := []larkopenapi.MessageReaction{reaction}
			if scenario == "removed" {
				reactions = nil
			}
			if scenario == "ambiguous" {
				other := item
				other.ID = "other"
				siblings = append(siblings, other)
			}
			preflight := func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
				if scenario == "read-failed" {
					return AbeeTodoEvidence{}, errors.New("no evidence")
				}
				source := AbeeTodoEvidenceSource{Handle: "om", Version: "v1", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339Nano)}
				if scenario == "edited-after-done" {
					source.UpdatedAt = now.Format(time.RFC3339Nano)
				}
				return AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{source}}, nil
			}
			api := &doneCompletionAPIFake{reactionItems: []larkopenapi.MessageReaction{reaction}}
			if scenario == "removed-at-api" {
				api.reactionItems = nil
			}
			if scenario == "api-failure" {
				api.reactionErr = errors.New("read failed")
			}
			_ = RunAbeeTodoDoneItem(context.Background(), store, api, proof, siblings, reactions, now.Add(-time.Hour), 100, preflight, func() time.Time { return now })
			expected := 0
			if scenario == "valid" {
				expected = 1
			}
			if store.fulfilled != expected {
				t.Fatal("source gate failed", scenario, store.fulfilled)
			}
		})
	}
}
