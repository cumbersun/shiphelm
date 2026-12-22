package logic

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeTodoSourceReader interface {
	GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error)
}

// Only a witnessed in-scope revision has a source-local recovery path. Read
// failures, missing responses and cross-origin identities stay fail-closed.
type abeeTodoSourceRevisionError struct{ SourceHandle, Code string }

func (e *abeeTodoSourceRevisionError) Error() string {
	return fmt.Sprintf("%s: source %s (%s)", errAbeeTodoReviewedEvidenceChanged, e.SourceHandle, e.Code)
}
func (e *abeeTodoSourceRevisionError) Unwrap() error { return errAbeeTodoReviewedEvidenceChanged }

// RequireAbeeTodoSourceFreshness re-reads every current-window source after
// inference. A changed, missing or recalled message invalidates the review.
// The item submission and remote execution gates must repeat this check.
func RequireAbeeTodoSourceFreshness(ctx context.Context, reader abeeTodoSourceReader, evidence AbeeTodoEvidence) error {
	if reader == nil || evidence.parts == nil || evidence.ChatID == "" {
		return fmt.Errorf("Abee TODO source recheck requires reader and frozen evidence")
	}
	all := make(map[string]AbeeTodoEvidenceSource, len(evidence.Sources)+len(evidence.ContextSources))
	for _, source := range evidence.Sources {
		all[source.Handle] = source
	}
	for _, source := range evidence.ContextSources {
		all[source.Handle] = source
	}
	cache := map[string][]larkopenapi.ChatMessage{}
	for _, source := range append(append([]AbeeTodoEvidenceSource(nil), evidence.Sources...), evidence.ContextSources...) {
		fetchID := source.Handle
		seen := map[string]bool{fetchID: true}
		for upper := source.UpperMessageID; upper != ""; {
			parent, exists := all[upper]
			if !exists || seen[upper] {
				return fmt.Errorf("Abee TODO forwarded source %s lost its received envelope", source.Handle)
			}
			seen[upper] = true
			fetchID = upper
			upper = parent.UpperMessageID
		}
		items, cached := cache[fetchID]
		var err error
		if !cached {
			items, err = reader.GetMessageContents(ctx, fetchID)
			if err == nil {
				cache[fetchID] = items
			}
		}
		if err != nil {
			return fmt.Errorf("re-read Abee TODO source %s: %w", fetchID, err)
		}
		var found *larkopenapi.ChatMessage
		for i := range items {
			if items[i].MessageID == source.Handle {
				if found != nil {
					return fmt.Errorf("Abee TODO source %s appeared twice", source.Handle)
				}
				found = &items[i]
			}
		}
		if found == nil || found.Deleted || (source.FromOtherChat && found.ChatID == "") ||
			(!source.FromOtherChat && found.ChatID != "" && found.ChatID != evidence.ChatID) {
			if found != nil && found.Deleted && !source.FromOtherChat && (found.ChatID == evidence.ChatID || found.ChatID == "") {
				return &abeeTodoSourceRevisionError{SourceHandle: source.Handle, Code: "SOURCE_RECALLED"}
			}
			return fmt.Errorf("%w: Abee TODO source %s is missing, recalled or outside its frozen origin", errAbeeTodoReviewedEvidenceChanged, source.Handle)
		}
		message := *found
		if message.ChatID == "" && !source.FromOtherChat {
			message.ChatID = evidence.ChatID
		}
		version, err := abeeTodoMessageVersion(message)
		if latest, ok := evidence.latestRootVersions[source.Handle]; ok && (err != nil || version != latest) {
			return fmt.Errorf("%w: Abee TODO source %s changed after latest progress review", errAbeeTodoReviewedEvidenceChanged, source.Handle)
		}
		if err == nil && version != source.Version {
			if saved, ok := evidence.rootMetadata[source.Handle]; ok && saved.Version == source.Version {
				if normalized, verified := canonicalAbeeTodoRoot(message, saved, evidence.ChatID); verified {
					version, err = abeeTodoMessageVersion(normalized)
				}
			}
		}
		if err != nil || version != source.Version {
			end, endErr := time.Parse(time.RFC3339, evidence.WindowEnd)
			updated, updateErr := parseAbeeMessageTime(message.UpdateTime)
			if err == nil && endErr == nil && updateErr == nil && !updated.Before(end) && !source.FromOtherChat {
				return &abeeTodoSourceRevisionError{SourceHandle: source.Handle, Code: "SOURCE_CHANGED_AFTER_WINDOW"}
			}
			return fmt.Errorf("%w: Abee TODO source %s changed since frozen evidence", errAbeeTodoReviewedEvidenceChanged, source.Handle)
		}
	}
	return nil
}
