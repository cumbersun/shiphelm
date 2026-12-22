package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoDoneAPI interface {
	abeeTodoTaskCompleter
	abeeTodoDoneReactionReader
}

type abeeTodoDoneItemStore interface {
	abeeTodoCompletionStore
	FulfillBeforeCreate(context.Context, repo.AbeeTodoDoneProof) (bool, error)
}

func RunAbeeTodoDoneItem(ctx context.Context, store abeeTodoDoneItemStore, api abeeTodoDoneAPI, proof repo.AbeeTodoDoneProof, siblings []repo.AbeeTodoItem, reactions []larkopenapi.MessageReaction, activation time.Time, maxItems int, preflight func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error), now func() time.Time) error {
	if store == nil || api == nil || preflight == nil || now == nil || maxItems < 1 || maxItems > 1000 {
		return fmt.Errorf("Done item consumer dependencies unavailable")
	}
	reaction, ok := selectAbeeTodoDone(proof.Item, siblings, reactions)
	if !ok {
		return nil
	}
	proof.Reaction = reaction
	proof.Reactions, _ = repo.AbeeTodoOwnerDone(proof.Item, reactions)
	action, err := strconv.ParseInt(proof.Reactions[0].ActionTime, 10, 64)
	if err != nil || action <= 0 || action > now().UnixMilli() {
		return fmt.Errorf("invalid Done declaration time")
	}
	verify := func(checkCtx context.Context, item repo.AbeeTodoItem) error {
		evidence, err := preflight(checkCtx, item)
		if err != nil {
			return err
		}
		found := false
		for _, source := range evidence.Sources {
			if source.Handle != item.SourceMessageID {
				continue
			}
			if found || source.Version != item.SourceVersion || source.FromOtherChat || source.UpperMessageID != "" {
				return fmt.Errorf("Done original source not uniquely verified")
			}
			created, err := time.Parse(time.RFC3339Nano, source.CreatedAt)
			if err != nil || created.UnixMilli() > action {
				return fmt.Errorf("Done predates original source")
			}
			if source.UpdatedAt != "" {
				updated, err := time.Parse(time.RFC3339Nano, source.UpdatedAt)
				if err != nil || updated.UnixMilli() > action {
					return fmt.Errorf("Done predates source edit")
				}
			}
			found = true
		}
		if !found {
			return fmt.Errorf("Done original source missing from reviewed evidence")
		}
		current, err := api.ListMessageReactions(checkCtx, item.SourceMessageID, maxItems)
		if err != nil {
			return fmt.Errorf("Done current complete reaction set unavailable")
		}
		canonical, err := larkopenapi.CanonicalMessageReactions(current)
		if err != nil {
			return fmt.Errorf("Done current reaction set invalid")
		}
		digest := sha256.Sum256(canonical)
		if hex.EncodeToString(digest[:]) != proof.SnapshotVersion {
			return fmt.Errorf("Done current set differs from durable snapshot; wait for reconciliation")
		}
		return nil
	}
	if proof.Item.Status == "CREATED" || proof.Item.Status == "COMPLETED" {
		return RunAbeeTodoDoneCompletion(ctx, store, api, proof, activation, verify, now)
	}
	if err := verify(ctx, proof.Item); err != nil {
		return err
	}
	proof.VerifiedAt = now().UTC()
	applied, err := store.FulfillBeforeCreate(ctx, proof)
	if err != nil {
		return err
	}
	if !applied {
		return fmt.Errorf("Done fulfillment lost current evidence or item revision")
	}
	return nil
}
