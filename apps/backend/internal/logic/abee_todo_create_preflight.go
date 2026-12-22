package logic

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoRunLoader interface {
	Load(context.Context, string, string, string) (repo.AbeeTodoRun, error)
}

var errAbeeTodoReviewedEvidenceChanged = errors.New("Abee TODO reviewed evidence changed before creation")

// RequireAbeeTodoCreationEvidence re-reads the entire reviewed window after a
// claim and before any remote create request. It does not change the item state
// or grant permission to call Lark without a verified message-level source URL.
func RequireAbeeTodoCreationEvidence(ctx context.Context, item repo.AbeeTodoItem,
	runs abeeTodoRunLoader, membership abeeTodoMembershipReader, binding abeeTodoBindingReader,
	reader abeeTodoHistorySourceReader, index abeeTodoThreadIndex,
	resources larkabee.LarkResourceLookup, contractDigest string,
	now func() time.Time, membershipMaxAge time.Duration, compatibleSingleOwnerContracts ...string) (AbeeTodoEvidence, error) {
	return requireAbeeTodoReviewedEvidence(ctx, item, runs, membership, binding, reader, index, resources, contractDigest, now, membershipMaxAge, false, compatibleSingleOwnerContracts...)
}

// requireAbeeTodoReviewedEvidence shares the complete read-only evidence gate
// between creation and Done consumption; it grants no Task write capability.
func requireAbeeTodoReviewedEvidence(ctx context.Context, item repo.AbeeTodoItem,
	runs abeeTodoRunLoader, membership abeeTodoMembershipReader, binding abeeTodoBindingReader,
	reader abeeTodoHistorySourceReader, index abeeTodoThreadIndex, resources larkabee.LarkResourceLookup,
	contractDigest string, now func() time.Time, membershipMaxAge time.Duration, done bool, compatibleSingleOwnerContracts ...string) (AbeeTodoEvidence, error) {
	return requireAbeeTodoReviewedEvidenceWithContracts(ctx, item, runs, membership, binding, reader, index, resources, contractDigest, now, membershipMaxAge, done, nil, compatibleSingleOwnerContracts...)
}

func requireAbeeTodoReviewedEvidenceWithContracts(ctx context.Context, item repo.AbeeTodoItem,
	runs abeeTodoRunLoader, membership abeeTodoMembershipReader, binding abeeTodoBindingReader,
	reader abeeTodoHistorySourceReader, index abeeTodoThreadIndex, resources larkabee.LarkResourceLookup,
	contractDigest string, now func() time.Time, membershipMaxAge time.Duration, done bool, compatibleReviewedContracts []string, compatibleSingleOwnerContracts ...string) (AbeeTodoEvidence, error) {
	validItem := item.Status == "PRECHECKING" && item.TaskGUID == ""
	if done {
		validItem = ((item.Status == "PENDING" || item.Status == "PRECHECKING" || item.Status == "PRECHECK_BLOCKED") && item.TaskGUID == "") || ((item.Status == "CREATED" || item.Status == "COMPLETED") && item.TaskGUID != "")
	}
	var empty AbeeTodoEvidence
	if runs == nil || membership == nil || binding == nil || reader == nil || index == nil || now == nil ||
		membershipMaxAge <= 0 || !validItem || item.RunID == "" ||
		item.Environment == "" || item.AppID == "" || item.ChatID == "" || item.SourceMessageID == "" ||
		item.SourceVersion == "" || item.MembershipGeneration < 1 || contractDigest == "" {
		return empty, fmt.Errorf("Abee TODO creation preflight requires claimed item, run and readers")
	}
	run, err := runs.Load(ctx, item.RunID, item.Environment, item.AppID)
	if err != nil {
		return empty, err
	}
	if run.ID != item.RunID || run.Environment != item.Environment || run.AppID != item.AppID ||
		run.ChatID != item.ChatID || run.MembershipGeneration != item.MembershipGeneration ||
		run.RunKind != item.RunKind || run.DebugRunID != item.DebugRunID ||
		!(abeeTodoContractAllowsItem(run.ContractDigest, contractDigest, item, compatibleSingleOwnerContracts) || abeeTodoReviewedContractCompatible(run.ContractDigest, contractDigest, compatibleReviewedContracts)) || run.ReviewDisposition != "ready" ||
		run.ReviewDigest == "" || run.SubmittedAt == nil || run.ReviewedAt.IsZero() ||
		!repo.AbeeTodoReviewMatchesItem(run, item) || run.WindowStart.IsZero() ||
		!run.WindowStart.Before(run.WindowEnd) || now().Before(run.WindowEnd) {
		return empty, fmt.Errorf("Abee TODO claimed item disagrees with submitted review")
	}
	status, err := membership.Status(ctx, item.Environment, item.AppID, item.ChatID, now(), membershipMaxAge)
	if err != nil {
		return empty, fmt.Errorf("recheck Abee TODO membership: %w", err)
	}
	baseline, err := AbeeTodoFormalBaseline(status, now())
	if err != nil || status.Generation != run.MembershipGeneration || baseline.After(run.WindowStart) {
		return empty, fmt.Errorf("Abee TODO membership no longer covers reviewed window")
	}
	group, err := LoadAbeeTodoGroupContext(ctx, membership, binding, item.Environment, item.AppID, item.ChatID, now(), membershipMaxAge)
	if err != nil {
		return empty, fmt.Errorf("Abee TODO group context changed: %w", err)
	}
	if group.MembershipGeneration != run.MembershipGeneration {
		return empty, fmt.Errorf("Abee TODO group generation changed")
	}
	if len(item.AssigneeOpenIDs) > 0 {
		if err := requireAbeeTodoSharedMembers(ctx, reader, item); err != nil {
			return empty, err
		}
	}
	if !done {
		if err := requireAbeeTodoNonBotOwners(ctx, reader, item.OwnerIDs()); err != nil {
			return empty, err
		}
	}
	partition, partitionErr := decodeAbeeTodoResourcePartition(run.ResourcePartition)
	if partitionErr != nil {
		return empty, partitionErr
	}
	canonicalReader := &abeeTodoRootMetadataReader{abeeTodoHistorySourceReader: reader, chat: item.ChatID, roots: partition.RootMetadata, current: make(map[string]larkopenapi.ChatMessage)}
	reader = canonicalReader
	var evidence AbeeTodoEvidence
	if run.SourceEditMessageID != "" {
		if run.SourceEditMessageID != item.SourceMessageID {
			return empty, fmt.Errorf("source edit review cannot create a Task or authorize another source")
		}
		if !done {
			authorizer, ok := runs.(interface {
				PendingSourceEditAuthorized(context.Context, repo.AbeeTodoItem) (bool, error)
			})
			if !ok {
				return empty, fmt.Errorf("pending edit creation requires same-item audit")
			}
			authorized, authErr := authorizer.PendingSourceEditAuthorized(ctx, item)
			if authErr != nil {
				return empty, authErr
			}
			if !authorized {
				return empty, fmt.Errorf("pending edit has no matching undispatched audit")
			}
		}
		messages, readErr := reader.GetMessageContents(ctx, run.SourceEditMessageID)
		if readErr != nil || len(messages) != 1 || messages[0].MessageID != item.SourceMessageID || messages[0].ChatID != item.ChatID || messages[0].Deleted {
			return empty, fmt.Errorf("edited source is unavailable in its original group")
		}
		material, readErr := ReadAbeeTodoResources(ctx, resources, messages)
		if readErr != nil {
			return empty, readErr
		}
		evidence, err = BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
			ChatID: item.ChatID, WindowStart: run.WindowStart, WindowEnd: run.WindowEnd,
			Complete: true, Messages: messages, Resources: material, ResourceLookup: resources,
		}, group)
		if err == nil && partition.BotOpenID != "" {
			evidence, err = bindAbeeTodoBotIdentity(ctx, reader, evidence)
		}
	} else {
		var known []string
		if baseline.Before(run.WindowStart) {
			ready, err := index.CoverageReady(ctx, item.Environment, item.AppID, item.ChatID,
				run.MembershipGeneration, baseline, run.WindowStart)
			if err != nil {
				return empty, fmt.Errorf("recheck Abee TODO thread coverage: %w", err)
			}
			if !ready {
				return empty, ErrAbeeThreadCoverageUnknown
			}
			known, err = index.KnownThreadIDs(ctx, item.Environment, item.AppID, item.ChatID, run.MembershipGeneration)
			if err != nil {
				return empty, fmt.Errorf("recheck Abee TODO old threads: %w", err)
			}
		}
		evidence, err = CollectAbeeTodoWindowEvidence(ctx, reader, membership, AbeeTodoWindowCollectionInput{
			FrozenIsolationVersion:   partition.ReviewIsolationVersion,
			FrozenUnavailableContext: partition.UnavailableContextIDs,
			FrozenReadOnlySources:    partition.ReadOnlySourceHandles,
			Environment:              item.Environment, AppID: item.AppID, Group: group,
			WindowStart: run.WindowStart, WindowEnd: run.WindowEnd, CoverageComplete: true,
			KnownThreadIDs: known, MembershipMaxAge: membershipMaxAge, ResourceLookup: resources,
			IndexedMessageIDs: partition.CollectedSourceHandles,
			RunKind:           run.RunKind, DebugRunID: run.DebugRunID, ResourceFailures: partition.recorder(), FrozenResourceFailures: partition.UnavailableSources, RetrySourceIDs: partition.RetrySourceHandles, RetryAttempt: partition.RetryAttempt,
		}, now)
	}
	if err != nil {
		return empty, err
	}
	// Keep current navigation/thread discovery separate from frozen model input.
	// Later same-topic completion replies must never disappear in normalization.
	evidence.rootMetadata = partition.RootMetadata
	evidence.latestRootVersions = make(map[string]string)
	for id, m := range canonicalReader.current {
		evidence.sourceNavigation[id] = m
	}
	// Legacy receipts retain their original evidence contract on replay.
	evidence.ReviewIsolationVersion = partition.ReviewIsolationVersion
	if partition.Enabled {
		// A newly visible tombstone outside the frozen input is diagnostic,
		// not a change to the reviewed messages. A recall of an actual source
		// or context still removes that content and fails the digest below.
		for id, code := range evidence.UnavailableSources {
			if code == "SOURCE_RECALLED" && partition.UnavailableSources[id] == "" {
				delete(evidence.UnavailableSources, id)
			}
		}
		if len(evidence.UnavailableSources) == 0 {
			evidence.UnavailableSources = nil
		}
	}
	digest, err := evidence.Digest()
	if err != nil || digest != run.EvidenceDigest {
		return empty, errAbeeTodoReviewedEvidenceChanged
	}
	found := false
	for _, source := range evidence.Sources {
		if source.Handle == item.SourceMessageID && source.Version == item.SourceVersion {
			found = true
			break
		}
	}
	if !found {
		return empty, fmt.Errorf("Abee TODO claimed source is absent from reviewed window")
	}
	if err := RequireAbeeTodoSourceFreshness(ctx, reader, evidence); err != nil {
		return empty, err
	}
	if err := RequireAbeeTodoResourceFreshness(ctx, evidence); err != nil {
		return empty, err
	}
	if err := RequireAbeeTodoItemGroupGeneration(ctx, membership, item, now(), membershipMaxAge); err != nil {
		return empty, err
	}
	evidence.pendingSourceEdit = !done && run.SourceEditMessageID != ""
	if !done && run.SourceEditMessageID == "" {
		evidence.pendingSourceRecovery, err = authorizeAbeeTodoRecoveryWindow(ctx, runs, run, item, evidence, partition)
		if err != nil {
			return empty, err
		}
	}
	evidence.recoveryParentRunID = partition.RecoveryParentRunID
	evidence.membershipBaseline = baseline
	return evidence, nil
}

// Compatibility never rewrites old receipts or grants a shared-owner interpretation
// to a contract that was reviewed under the single-owner schema.
func abeeTodoContractAllowsItem(reviewed, current string, item repo.AbeeTodoItem, compatible []string) bool {
	if reviewed == current {
		return true
	}
	if !validAbeeTodoReviewDigest(reviewed) || !validAbeeTodoReviewDigest(current) || len(item.OwnerIDs()) != 1 {
		return false
	}
	for _, old := range compatible {
		if old == reviewed {
			return true
		}
	}
	return false
}

// Compatibility only selects an explicitly reviewed predecessor. The caller
// still checks the complete original run, owners, source versions and digest;
// no current model output reinterprets or rewrites that historical receipt.
func abeeTodoReviewedContractCompatible(reviewed, current string, allowed []string) bool {
	if !validAbeeTodoReviewDigest(reviewed) || !validAbeeTodoReviewDigest(current) {
		return false
	}
	for _, digest := range allowed {
		if digest == reviewed {
			return true
		}
	}
	return false
}
