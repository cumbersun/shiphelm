package logic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

// executeSupplement reuses the same-GUID PATCH protocol. The original source
// version remains untouched; both the original and follow-up evidence must
// still reproduce. It cannot create, reassign, change due dates or complete.
func (e *abeeTodoSourceEditor) executeSupplement(ctx context.Context, s repo.AbeeTodoSourceRecheck, intent repo.AbeeTodoEditIntent) error {
	if intent.MutationKind != "supplement" || intent.ExecuteAfter == nil || intent.Before.SourceVersion != intent.After.SourceVersion || intent.Before.Summary != intent.After.Summary || intent.Before.DueDate != intent.After.DueDate || !sameTodoSupplementTime(intent.Before.DueAt, intent.After.DueAt) {
		return fmt.Errorf("supplement escaped append-only Task scope")
	}
	if e.now().Before(*intent.ExecuteAfter) {
		return nil
	}
	loader, ok := e.runs.(abeeTodoRunLoader)
	if !ok {
		return fmt.Errorf("supplement requires frozen run loader")
	}
	run, err := loader.Load(ctx, intent.RunID, intent.Environment, intent.AppID)
	if err != nil {
		return err
	}
	if run.SourceEditMessageID != "" || (run.ContractDigest != e.contractDigest && !abeeTodoReviewedContractCompatible(run.ContractDigest, e.contractDigest, e.compatibleContracts)) || run.EvidenceDigest != intent.EvidenceDigest || run.ReviewDigest != intent.ReviewDigest || run.ReviewDisposition != "ready" || run.SubmittedAt == nil || run.ChatID != intent.ChatID || run.MembershipGeneration != intent.MembershipGeneration {
		return fmt.Errorf("supplement lost independent durable review")
	}
	var evidence AbeeTodoEvidence
	if !intent.SupplementEvidenceLegacy && fmt.Sprintf("%x", sha256.Sum256(intent.SupplementEvidence)) != run.EvidenceDigest {
		return fmt.Errorf("supplement exact evidence no longer matches frozen review")
	}
	decoder := json.NewDecoder(strings.NewReader(string(intent.SupplementEvidence)))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(&evidence) != nil || decoder.Decode(&extra) != io.EOF {
		return fmt.Errorf("supplement evidence is invalid")
	}
	evidence.parts = map[string][]string{}
	for _, source := range append(append([]AbeeTodoEvidenceSource(nil), evidence.Sources...), evidence.ContextSources...) {
		evidence.parts[source.Handle] = abeeTodoBusinessTextParts(source.ContentJSON)
	}
	partition, err := decodeAbeeTodoResourcePartition(run.ResourcePartition)
	if err != nil {
		return err
	}
	evidence.rootMetadata = partition.RootMetadata
	evidence.resourceLookup = e.resources
	digest, err := evidence.Digest()
	if err == nil && digest != run.EvidenceDigest && intent.SupplementEvidenceLegacy {
		// Legacy JSONB objects lost mention key order. Restore only that byte
		// representation from the same-version original messages, then require
		// the exact original digest again. Semantic equality alone never grants
		// permission to PATCH or changes the frozen review.
		if err = restoreAbeeTodoSupplementMentionBytes(ctx, e.reader, &evidence); err == nil {
			digest, err = evidence.Digest()
		}
	}
	if err != nil || digest != run.EvidenceDigest {
		return fmt.Errorf("supplement evidence no longer matches frozen review")
	}
	var parameters repo.AbeeTodoSupplementParameters
	if json.Unmarshal(intent.SupplementParameters, &parameters) != nil || parameters.SourceMessageID == "" || parameters.SourceVersion == "" || parameters.SourceSenderOpenID == "" || strings.TrimSpace(parameters.DescriptionAddition) == "" || intent.After.Description != strings.TrimSpace(intent.Before.Description+"\n"+parameters.DescriptionAddition) {
		return fmt.Errorf("supplement append-only parameters changed")
	}
	var original, current *AbeeTodoEvidenceSource
	for _, source := range append(append([]AbeeTodoEvidenceSource(nil), evidence.Sources...), evidence.ContextSources...) {
		source := source
		if source.Handle == intent.SourceMessageID {
			original = &source
		}
		if source.Handle == parameters.SourceMessageID {
			current = &source
		}
	}
	if original == nil || current == nil || original.Version != intent.Before.SourceVersion || current.Version != parameters.SourceVersion || current.SenderOpenID != parameters.SourceSenderOpenID || current.UpperMessageID != "" || current.FromOtherChat || original.FromOtherChat {
		return fmt.Errorf("supplement original or new source identity changed")
	}
	authorized := current.SenderOpenID == original.SenderOpenID
	for _, id := range intent.Before.OwnerIDs() {
		authorized = authorized || current.SenderOpenID == id
	}
	if !authorized {
		return fmt.Errorf("supplement author has no original Task authority")
	}
	verify := func(check context.Context) error {
		if err := RequireAbeeTodoItemGroupGeneration(check, e.membership, intent.Before, e.now(), e.maxAge); err != nil {
			return err
		}
		if err := e.participants(check, intent.ChatID, current.SenderOpenID, intent.Before.OwnerIDs()...); err != nil {
			return err
		}
		if err := RequireAbeeTodoSourceFreshness(check, e.reader, evidence); err != nil {
			return err
		}
		return RequireAbeeTodoResourceFreshness(check, evidence)
	}
	if intent.Status == "PATCH_UNKNOWN" {
		return RunAbeeTodoSourceEdit(ctx, e.items, e.api, intent, nil, e.maxAge, e.now)
	}
	if err := verify(ctx); err != nil {
		if errors.Is(err, errAbeeTodoReviewedEvidenceChanged) {
			if _, deferErr := e.items.DeferSourceEdit(ctx, intent, "SUPPLEMENT_SOURCE_CHANGED"); deferErr != nil {
				return deferErr
			}
		}
		return err
	}
	claimed, ok, err := e.items.ClaimSourceEdit(ctx, intent.ID, s, e.maxAge)
	if err != nil || !ok {
		return err
	}
	return RunAbeeTodoSourceEdit(ctx, e.items, e.api, claimed, verify, e.maxAge, e.now)
}

func sameTodoSupplementTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
