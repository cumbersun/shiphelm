package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// Store only the original root version and API update timestamp, never a second
// message body. This is excluded from the inference digest. Replaying it must
// reproduce that exact version AND the complete original run digest.
type abeeTodoRootMetadata struct {
	Version    string `json:"version"`
	UpdateTime string `json:"update_time"`
}

func (e *AbeeTodoEvidence) rememberRootMetadata(m larkopenapi.ChatMessage, version string) {
	if m.ThreadID != "" || m.RootID != "" || m.ParentID != "" || m.UpperMessageID != "" || m.Deleted || m.Sender.SenderType != "user" {
		return
	}
	if e.rootMetadata == nil {
		e.rootMetadata = make(map[string]abeeTodoRootMetadata)
	}
	e.rootMetadata[m.MessageID] = abeeTodoRootMetadata{Version: version, UpdateTime: m.UpdateTime}
}

// Lark can attach thread_id and advance update_time when a root receives its
// first reply. No content, sender, mention, attachment, ancestry or recall bit
// is ignored: after restoring just those two fields the full SHA256 must equal
// the saved version. Existing threads, forwards and actual edits stay strict.
func canonicalAbeeTodoRoot(m larkopenapi.ChatMessage, saved abeeTodoRootMetadata, chat string) (larkopenapi.ChatMessage, bool) {
	if saved.Version == "" || m.ChatID != chat || m.ThreadID == "" || m.RootID != "" || m.ParentID != "" || m.UpperMessageID != "" || m.Deleted || m.Sender.SenderType != "user" {
		return m, false
	}
	if m.ThreadMessagePosition != "" && m.ThreadMessagePosition != "-1" {
		return m, false
	}
	currentAt, err := parseAbeeMessageTime(m.UpdateTime)
	if err != nil {
		return m, false
	}
	if saved.UpdateTime != "" {
		oldAt, err := parseAbeeMessageTime(saved.UpdateTime)
		if err != nil || currentAt.Before(oldAt) {
			return m, false
		}
	}
	copy := m
	copy.ThreadID, copy.UpdateTime = "", saved.UpdateTime
	version, err := abeeTodoMessageVersion(copy)
	if err != nil || version != saved.Version {
		return m, false
	}
	return copy, true
}

type abeeTodoRootMetadataReader struct {
	abeeTodoHistorySourceReader
	chat    string
	roots   map[string]abeeTodoRootMetadata
	current map[string]larkopenapi.ChatMessage
}

func (r *abeeTodoRootMetadataReader) normalize(rows []larkopenapi.ChatMessage) []larkopenapi.ChatMessage {
	out := append([]larkopenapi.ChatMessage(nil), rows...)
	for i, m := range out {
		if m.ChatID == "" {
			m.ChatID = r.chat
		}
		if normalized, ok := canonicalAbeeTodoRoot(m, r.roots[m.MessageID], r.chat); ok {
			r.current[m.MessageID] = m
			out[i] = normalized
		}
	}
	return out
}
func (r *abeeTodoRootMetadataReader) ListChatMessages(ctx context.Context, chat string, start, end time.Time) ([]larkopenapi.ChatMessage, error) {
	rows, err := r.abeeTodoHistorySourceReader.ListChatMessages(ctx, chat, start, end)
	if err != nil {
		return nil, err
	}
	return r.normalize(rows), nil
}
func (r *abeeTodoRootMetadataReader) ListThreadMessages(ctx context.Context, thread string) ([]larkopenapi.ChatMessage, error) {
	rows, err := r.abeeTodoHistorySourceReader.ListThreadMessages(ctx, thread)
	if err != nil {
		return nil, err
	}
	return r.normalize(rows), nil
}
func (r *abeeTodoRootMetadataReader) GetMessageContents(ctx context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	rows, err := r.abeeTodoHistorySourceReader.GetMessageContents(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.normalize(rows), nil
}
