package logic

import (
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// Material is witnessed and versioned, but its contents have not been read.
// Unknown origins, recalled messages and broken envelopes never qualify.
func abeeTodoOpaqueMaterial(m larkopenapi.ChatMessage, code string) bool {
	if code != "RESOURCE_UNAVAILABLE" && code != "RESOURCE_BUDGET_EXCEEDED" {
		return false
	}
	if m.MessageID == "" || m.ChatID == "" || m.Deleted || m.UpperMessageID != "" || m.Sender.SenderType != "user" || m.Sender.ID == "" || !json.Valid([]byte(m.Body.Content)) {
		return false
	}
	switch m.MsgType {
	case "media", "image", "audio", "file":
		return true
	}
	return false
}

// Only proves readability. Both experts must independently decide whether the
// action needs the material; keywords and text length cannot decide that here.
func abeeTodoReadableMaterialReplies(all []larkopenapi.ChatMessage, failed map[string]string) map[string]bool {
	byID := map[string]larkopenapi.ChatMessage{}
	for _, m := range all {
		byID[m.MessageID] = m
	}
	readable := map[string]bool{}
	for _, m := range all {
		if m.MsgType != "text" || m.Deleted || m.UpperMessageID != "" || m.Sender.SenderType != "user" || m.Sender.ID == "" || failed[m.MessageID] != "" {
			continue
		}
		var body any
		if json.Unmarshal([]byte(m.Body.Content), &body) != nil || abeeTodoNeedsResourceRead(m.MsgType, body) {
			continue
		}
		hasMaterial, valid := false, true
		for _, id := range []string{m.RootID, m.ParentID} {
			if id == "" || failed[id] == "" {
				continue
			}
			parent := byID[id]
			if parent.ChatID != m.ChatID || !abeeTodoOpaqueMaterial(parent, failed[id]) {
				valid = false
				break
			}
			hasMaterial = true
		}
		// Do not hide another unread reply/forward in the same family. This
		// exception is solely for the directly witnessed material parent.
		for _, other := range all {
			if failed[other.MessageID] == "" || other.MessageID == m.RootID || other.MessageID == m.ParentID {
				continue
			}
			related := (m.ThreadID != "" && other.ThreadID == m.ThreadID) ||
				(m.RootID != "" && (other.RootID == m.RootID || other.ParentID == m.RootID)) ||
				other.ParentID == m.MessageID || other.RootID == m.MessageID
			if related {
				valid = false
				break
			}
		}
		if hasMaterial && valid {
			readable[m.MessageID] = true
		}
	}
	return readable
}

func propagateAbeeTodoResourceFailures(all []larkopenapi.ChatMessage, failed map[string]string, legacy bool) {
	if legacy {
		propagateAbeeTodoSourceFailures(all, failed)
		return
	}
	readable := abeeTodoReadableMaterialReplies(all, failed)
	dependent := make([]larkopenapi.ChatMessage, 0, len(all))
	for _, m := range all {
		if !readable[m.MessageID] {
			dependent = append(dependent, m)
		}
	}
	propagateAbeeTodoSourceFailures(dependent, failed)
}

func abeeTodoHasUnavailableContext(e AbeeTodoEvidence) bool {
	for _, source := range e.ContextSources {
		if source.ResourceAvailability == "unavailable" {
			return true
		}
	}
	return false
}

func validateAbeeTodoContextIndependence(e AbeeTodoEvidence, sourceID, quote, decision string) error {
	if quote == "" {
		if decision == "create" && (abeeTodoHasUnavailableContext(e) || abeeTodoSourceHasUnreadReferences(e, sourceID)) {
			return fmt.Errorf("unavailable context requires an independently grounded action quote")
		}
		return nil
	}
	for _, text := range e.parts[sourceID] {
		if strings.Contains(text, quote) {
			return nil
		}
	}
	return fmt.Errorf("context independence quote is absent from current source")
}

// The unchanged original body is the source of truth. A URL is visible input,
// never proof of its contents; both experts must ground each action in text.
func abeeTodoSourceHasUnreadReferences(e AbeeTodoEvidence, sourceID string) bool {
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.Sources...), e.ContextSources...) {
		if s.Handle != sourceID {
			continue
		}
		var body any
		return json.Unmarshal([]byte(s.ContentJSON), &body) == nil && abeeTodoHasExternalLink(body)
	}
	return false
}
