package logic

import (
	"context"
	"fmt"
	"time"
)

func refreshAbeeTodoRevisionContext(ctx context.Context, membership abeeTodoMembershipReader, sources abeeTodoSourceReader,
	original, reduced AbeeTodoEvidence, reviewed AbeeTodoReview, input AbeeTodoAgentRunInput, now func() time.Time) (AbeeTodoEvidence, map[string]string, error) {
	reader, ok := sources.(abeeTodoHistorySourceReader)
	if !ok {
		return AbeeTodoEvidence{}, nil, fmt.Errorf("source revision isolation requires complete fresh history")
	}
	start, _ := time.Parse(time.RFC3339, original.WindowStart)
	oldEnd, _ := time.Parse(time.RFC3339, original.WindowEnd)
	end := now().Truncate(time.Second)
	if !end.After(oldEnd) {
		return AbeeTodoEvidence{}, nil, fmt.Errorf("source revision context window has not closed")
	}
	group := AbeeTodoGroupContext{ChatID: original.ChatID, GroupScope: original.GroupScope, GroupRequirement: original.GroupRequirement, MembershipGeneration: original.MembershipGeneration}
	versions := map[string]string{}
	var indexed []string
	for _, s := range original.Sources {
		versions[s.Handle] = s.Version
		if s.UpperMessageID == "" {
			indexed = append(indexed, s.Handle)
		}
	}
	failed := map[string]string{}
	for id, code := range reduced.UnavailableSources {
		failed[id] = code
	}
	for remaining := len(original.Sources); remaining > 0; remaining-- {
		ids := []string{}
		for _, s := range reduced.Sources {
			ids = append(ids, s.Handle)
		}
		if len(ids) == 0 {
			return reduced, failed, nil
		}
		fresh, err := CollectAbeeTodoWindowEvidence(ctx, reader, membership, AbeeTodoWindowCollectionInput{
			Environment: input.Environment, AppID: input.AppID, RunKind: input.RunKind, DebugRunID: input.DebugRunID, Group: group,
			WindowStart: start, WindowEnd: end, CoverageComplete: true, KnownThreadIDs: original.threadIDs, IndexedMessageIDs: indexed,
			RetrySourceIDs: ids, RetryAttempt: original.RetryAttempt, MembershipMaxAge: input.MembershipMaxAge, ResourceLookup: input.ResourceLookup,
			ResourceFailures: abeeTodoReadOnlyResourceFailures{}, FrozenResourceFailures: original.UnavailableSources, FrozenIsolationVersion: original.ReviewIsolationVersion,
		}, now)
		if err != nil {
			return AbeeTodoEvidence{}, nil, err
		}
		// Old external context has no proven source-local dependency boundary.
		contextVersions := map[string]string{}
		for _, s := range fresh.ContextSources {
			contextVersions[s.Handle] = s.Version
		}
		for _, s := range original.ContextSources {
			if contextVersions[s.Handle] != s.Version {
				return AbeeTodoEvidence{}, nil, fmt.Errorf("%w: old context changed during revision recovery", errAbeeTodoReviewedEvidenceChanged)
			}
		}
		changed := ""
		for _, s := range fresh.Sources {
			if versions[s.Handle] != s.Version {
				changed = s.Handle
				break
			}
		}
		for id, code := range fresh.UnavailableSources {
			failed[id] = code
		}
		if changed != "" {
			next, ok := isolateAbeeTodoSourceRevision(reduced, reviewed, &abeeTodoSourceRevisionError{SourceHandle: changed, Code: "SOURCE_CHANGED_AFTER_WINDOW"})
			if !ok {
				return AbeeTodoEvidence{}, nil, fmt.Errorf("source revision recovery made no bounded progress")
			}
			reduced = next
			for id, code := range reduced.UnavailableSources {
				failed[id] = code
			}
			continue
		}
		wanted := []string{}
		for _, s := range fresh.Sources {
			wanted = append(wanted, s.Handle)
		}
		_, seed, _, err := abeeTodoReviewPack(original, *reviewed.extractionProposal, wanted, []byte(`{}`))
		if err != nil {
			return AbeeTodoEvidence{}, nil, err
		}
		// New or changed material was never read by the extractor. Take the
		// normal extraction path for this smaller input when that is the case.
		resourcesUnchanged := true
		known := map[string]string{}
		keptResources := map[string]bool{}
		for _, r := range original.Resources {
			known[r.Handle] = r.SHA256 + ":" + r.SourceVersion
		}
		for _, r := range fresh.Resources {
			resourcesUnchanged = resourcesUnchanged && known[r.Handle] == r.SHA256+":"+r.SourceVersion
			keptResources[r.Handle] = true
		}
		seed.ResourceCoverage = nil
		for _, row := range reviewed.extractionProposal.ResourceCoverage {
			if keptResources[row.ResourceHandle] {
				seed.ResourceCoverage = append(seed.ResourceCoverage, row)
			}
		}
		if resourcesUnchanged {
			fresh.extractionSeed = &seed
		}
		return fresh, failed, nil
	}
	return AbeeTodoEvidence{}, nil, fmt.Errorf("source revision isolation exceeded source bound")
}
