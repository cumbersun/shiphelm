package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"sort"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// Only complete actionable sources enter inference. A readable reply may be
// reviewed with explicitly unavailable material, never with invented contents.
func isolateAbeeTodoResources(ctx context.Context, lookup larkabee.LarkResourceLookup, sources, background []larkopenapi.ChatMessage, legacy ...bool) ([]larkopenapi.ChatMessage, []AbeeTodoResource, map[string]string) {
	failed := map[string]string{}
	all := append(append([]larkopenapi.ChatMessage(nil), sources...), background...)
	packs := map[string][]AbeeTodoResource{}
	var total int
	for _, m := range all {
		r, err := ReadAbeeTodoResources(ctx, lookup, []larkopenapi.ChatMessage{m})
		if err != nil {
			failed[m.MessageID] = "RESOURCE_UNAVAILABLE"
			continue
		}
		packBytes := 0
		for _, resource := range r {
			packBytes += len(resource.File.Data)
		}
		if int64(total+packBytes) > maxAbeeDailyAttachmentBytes {
			failed[m.MessageID] = "RESOURCE_BUDGET_EXCEEDED"
			continue
		}
		total += packBytes
		packs[m.MessageID] = r
	}
	propagateAbeeTodoResourceFailures(all, failed, len(legacy) > 0 && legacy[0])
	var healthy []larkopenapi.ChatMessage
	var resources []AbeeTodoResource
	for _, m := range sources {
		if failed[m.MessageID] == "" {
			healthy = append(healthy, m)
		}
	}
	for _, m := range all {
		if failed[m.MessageID] == "" {
			resources = append(resources, packs[m.MessageID]...)
		}
	}
	return healthy, resources, failed
}

func propagateAbeeTodoSourceFailures(all []larkopenapi.ChatMessage, failed map[string]string) {
	for changed := true; changed; {
		changed = false
		threads := map[string]bool{}
		for _, m := range all {
			if failed[m.MessageID] != "" {
				for _, parent := range []string{m.RootID, m.ParentID, m.UpperMessageID} {
					if parent != "" && failed[parent] == "" {
						failed[parent] = "DEPENDENCY_UNAVAILABLE"
						changed = true
					}
				}
			}
		}
		for _, m := range all {
			if failed[m.MessageID] != "" && m.ThreadID != "" {
				threads[m.ThreadID] = true
			}
		}
		for _, m := range all {
			if failed[m.MessageID] == "" && (failed[m.RootID] != "" || failed[m.ParentID] != "" || failed[m.UpperMessageID] != "" || (m.ThreadID != "" && threads[m.ThreadID])) {
				failed[m.MessageID] = "DEPENDENCY_UNAVAILABLE"
				changed = true
			}
		}
	}
}

// Match the parser's selected representation. A mirrored content_v2 is not a
// second attachment. Different representations remain an explicit failure.
func abeeTodoCanonicalPostInventory(body any) (int, bool) {
	m, ok := body.(map[string]any)
	if !ok {
		return abeeTodoPostResourceInventory(body)
	}
	if content, exists := m["content"]; exists {
		if v2, present := m["content_v2"]; present {
			a, _ := json.Marshal(content)
			b, _ := json.Marshal(v2)
			if string(a) != string(b) {
				return 0, true
			}
		}
		return abeeTodoPostResourceInventory(content)
	}
	return abeeTodoPostResourceInventory(body)
}

func collectAbeeTodoIsolatedEvidence(ctx context.Context, reader AbeeDailyHistoryReader, input AbeeTodoWindowCollectionInput, sources []larkopenapi.ChatMessage, collection AbeeDailyCollection, failures map[string]string) (AbeeTodoEvidence, error) {
	retryContext := map[string]bool{}
	if len(input.RetrySourceIDs) > 0 {
		wanted := map[string]bool{}
		for _, id := range input.RetrySourceIDs {
			wanted[id] = true
		}
		// A real reply is part of the same review family. Demoting it while
		// retrying its root discards previously accepted meeting details.
		// Unrelated sources remain read-only, and frozen v1-v3 receipts keep
		// their original selection so execution reproduces their exact digest.
		if input.FrozenIsolationVersion == 0 || input.FrozenIsolationVersion >= 4 {
			family := map[string]string{}
			var root func(string) string
			root = func(id string) string {
				if family[id] == "" {
					family[id] = id
				}
				if family[id] != id {
					family[id] = root(family[id])
				}
				return family[id]
			}
			for _, m := range sources {
				if m.UpperMessageID != "" || m.ChatID != input.Group.ChatID {
					continue
				}
				for _, id := range []string{m.RootID, m.ParentID, m.ThreadID} {
					if id != "" {
						family[root(id)] = root(m.MessageID)
					}
				}
			}
			selected := map[string]bool{}
			for id := range wanted {
				selected[root(id)] = true
			}
			for _, m := range sources {
				if m.UpperMessageID == "" && m.ChatID == input.Group.ChatID && selected[root(m.MessageID)] {
					wanted[m.MessageID] = true
				}
			}
			input.RetrySourceIDs = nil
			for id := range wanted {
				input.RetrySourceIDs = append(input.RetrySourceIDs, id)
			}
			sort.Strings(input.RetrySourceIDs)
		}
		var retrySources []larkopenapi.ChatMessage
		for _, source := range sources {
			if wanted[source.MessageID] {
				retrySources = append(retrySources, source)
			} else {
				// Keep cancellation/dependency context without re-opening this
				// independent source as a new extraction candidate.
				collection.ContextMessages = append(collection.ContextMessages, source)
				retryContext[source.MessageID] = true
			}
		}
		sources = retrySources
	}
	var background []larkopenapi.ChatMessage
	seen := map[string]bool{}
	for _, source := range sources {
		if len(collection.Warnings) > 0 && source.MsgType == "merge_forward" {
			failures[source.MessageID] = "FORWARD_UNAVAILABLE"
			continue
		}
		contextSources, err := collectAbeeTodoReferencedContext(ctx, reader, input.Group.ChatID, []larkopenapi.ChatMessage{source}, collection.Messages, collection.ContextMessages)
		if err != nil {
			failures[source.MessageID] = "REPLY_CONTEXT_UNAVAILABLE"
			continue
		}
		for _, m := range contextSources {
			if !seen[m.MessageID] {
				seen[m.MessageID] = true
				background = append(background, m)
			}
		}
	}
	for _, m := range input.TaskContextMessages {
		if !seen[m.MessageID] {
			seen[m.MessageID] = true
			background = append(background, m)
		}
	}
	primaryIDs := map[string]bool{}
	for _, m := range sources {
		primaryIDs[m.MessageID] = true
	}
	contextOnly := background[:0]
	for _, m := range background {
		if !primaryIDs[m.MessageID] {
			contextOnly = append(contextOnly, m)
		}
	}
	background = contextOnly
	legacy := input.FrozenIsolationVersion == 1
	healthy, resources, resourceFailures := isolateAbeeTodoResources(ctx, input.ResourceLookup, sources, background, legacy)
	for id, code := range resourceFailures {
		failures[id] = code
	}
	for id, code := range input.FrozenResourceFailures {
		if failures[id] == "" {
			failures[id] = code
		}
	}
	for id, code := range input.FrozenUnavailableContext {
		if failures[id] == "" {
			failures[id] = code
		}
	}
	all := append(append([]larkopenapi.ChatMessage(nil), sources...), background...)
	propagateAbeeTodoResourceFailures(all, failures, legacy)
	healthy = filterAbeeTodoHealthyMessages(healthy, failures)
	background = filterAbeeTodoHealthyMessages(background, failures)
	readOnlyIDs := retryContext
	unavailableContext := map[string]string{}
	if !legacy {
		byID := map[string]larkopenapi.ChatMessage{}
		for _, m := range all {
			byID[m.MessageID] = m
		}
		for _, m := range healthy {
			for _, id := range []string{m.RootID, m.ParentID} {
				parent := byID[id]
				if unavailableContext[id] == "" && parent.ChatID == input.Group.ChatID && abeeTodoOpaqueMaterial(parent, failures[id]) {
					background = append(background, parent)
					unavailableContext[id] = failures[id]
					readOnlyIDs[id] = true
				}
			}
		}
	}
	for _, id := range input.FrozenReadOnlySources {
		readOnlyIDs[id] = true
	}
	for _, m := range sources {
		s := AbeeTodoEvidenceSource{Handle: m.MessageID, UpperMessageID: m.UpperMessageID, RootID: m.RootID, ParentID: m.ParentID, ThreadID: m.ThreadID}
		if readOnlyIDs[m.MessageID] && abeeTodoReadableDeferredContext(s, failures[m.MessageID]) {
			background = append(background, m)
		}
	}
	retainedReadOnly := map[string]bool{}
	for _, m := range background {
		if readOnlyIDs[m.MessageID] {
			retainedReadOnly[m.MessageID] = true
		}
	}
	// A failed root/forward envelope must not survive as usable context.
	kept := map[string]bool{}
	for _, m := range append(append([]larkopenapi.ChatMessage(nil), healthy...), background...) {
		kept[m.MessageID] = true
	}
	retained := resources[:0]
	for _, r := range resources {
		if kept[r.SourceMessageID] && unavailableContext[r.SourceMessageID] == "" {
			retained = append(retained, r)
		}
	}
	primaryFailures := map[string]string{}
	for _, m := range sources {
		if code := failures[m.MessageID]; code != "" {
			primaryFailures[m.MessageID] = code
		}
	}
	// Failures discovered before source expansion still need a durable record.
	for id, code := range failures {
		if code == "SOURCE_RECALLED" || code == "SOURCE_CHANGED_AFTER_WINDOW" || code == abeeTodoSourceReadConflict {
			primaryFailures[id] = code
		}
	}
	if err := input.ResourceFailures.RecordResourceFailures(ctx, repo.AbeeTodoResourceRetry{Environment: input.Environment, AppID: input.AppID, ChatID: input.Group.ChatID, MembershipGeneration: input.Group.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID, WindowStart: input.WindowStart, WindowEnd: input.WindowEnd}, primaryFailures); err != nil {
		return AbeeTodoEvidence{}, err
	}
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{UnavailableContextIDs: unavailableContext, ReadOnlySourceIDs: retainedReadOnly, ChatID: input.Group.ChatID, WindowStart: input.WindowStart, WindowEnd: input.WindowEnd, Complete: true, Messages: healthy, ContextMessages: background, Resources: retained, ResourceLookup: input.ResourceLookup}, input.Group)
	if err != nil {
		return AbeeTodoEvidence{}, err
	}
	evidence.TaskContextDirectory = input.TaskContextDirectory
	evidence.TaskContextLookupComplete = input.TaskContextLookupComplete
	evidence.TaskContextLookupTruncated = input.TaskContextLookupTruncated
	if input.TaskContextLookupComplete {
		for _, target := range input.TaskContextMessages {
			if !kept[target.MessageID] || failures[target.MessageID] != "" {
				evidence.TaskContextLookupTruncated = true
			}
		}
	}
	evidence.isolationEnabled = true
	// Related retry sources now stay together. Give new collections a distinct
	// inference identity; historical intents keep the exact version they froze.
	evidence.ReviewIsolationVersion = 5
	if input.FrozenIsolationVersion > 0 {
		evidence.ReviewIsolationVersion = input.FrozenIsolationVersion
	}
	evidence.RetryAttempt = input.RetryAttempt
	evidence.UnavailableSources = primaryFailures
	evidence.RetrySourceHandles = append([]string(nil), input.RetrySourceIDs...)
	sort.Strings(evidence.RetrySourceHandles)
	return evidence, nil
}

func filterAbeeTodoHealthyMessages(messages []larkopenapi.ChatMessage, failures map[string]string) []larkopenapi.ChatMessage {
	var kept []larkopenapi.ChatMessage
	for _, m := range messages {
		if failures[m.MessageID] == "" {
			kept = append(kept, m)
		}
	}
	return kept
}
