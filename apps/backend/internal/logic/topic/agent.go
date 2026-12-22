package topic

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"go.mongodb.org/mongo-driver/bson"
	"strings"
	"unicode/utf8"
)

var ErrAgentValidation = errors.New("invalid topic agent arguments")

type AgentMutation struct {
	Kind            string            `json:"kind"`
	RoomID          string            `json:"room_id,omitempty"`
	TopicID         string            `json:"topic_id,omitempty"`
	ID              string            `json:"id,omitempty"`
	ExpectedVersion string            `json:"expected_version,omitempty"`
	Fields          map[string]string `json:"fields"`
}

func AgentVersion(row bson.M) string {
	copy := bson.M{}
	for k, v := range row {
		if k != "_id" && k != "_agentOperation" && k != "contextSearch" {
			copy[k] = v
		}
	}
	raw, _ := json.Marshal(copy)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func agentKind(kind string) string {
	switch kind {
	case "topic":
		return "topics"
	case "document":
		return "documents"
	case "message":
		return "messages"
	}
	return ""
}
func (s *Service) agentReady() error {
	if s.svc == nil || s.svc.AgentTopicRepo == nil || s.svc.RoomRepo == nil || s.svc.ThreadRepo == nil {
		return ErrTopicDisabled
	}
	return nil
}
func (s *Service) agentReadRaw(ctx context.Context, user, kind, id string) (bson.M, error) {
	if e := s.agentReady(); e != nil {
		return nil, e
	}
	row, e := s.svc.AgentTopicRepo.Get(ctx, kind, id)
	if e != nil {
		return nil, e
	}
	if kind == "rooms" {
		_, e = s.getRoomFor(ctx, user, id)
	} else {
		topic, _ := row["topicId"].(string)
		if kind == "topics" {
			topic = id
		}
		_, _, e = s.getThreadFor(ctx, user, topic)
	}
	if e != nil {
		return nil, e
	}
	if row["visibility"] == "private" {
		owner := row["createdByUserId"]
		if kind == "artifacts" {
			owner = row["ownerUserId"]
		}
		if owner != user {
			return nil, ErrForbidden
		}
	}
	return row, nil
}
func projectAgentTopic(kind string, row bson.M) map[string]any {
	keys := map[string][]string{"rooms": {"roomId", "name", "description", "status", "archived", "topicCount", "createdAt", "updatedAt"}, "topics": {"topicId", "roomId", "title", "summary", "status", "messageCount", "createdAt", "updatedAt"}, "documents": {"docId", "topicId", "roomId", "title", "content", "visibility", "createdByUserId", "version", "deliverableType", "createdAt", "updatedAt"}, "messages": {"messageId", "topicId", "roomId", "role", "authorUserId", "authorName", "content", "status", "parentMessageId", "replyCount", "createdAt", "updatedAt"}, "artifacts": {"artifactId", "topicId", "roomId", "title", "kind", "status", "visibility", "size", "versionNumber", "createdAt", "updatedAt"}}
	out := map[string]any{}
	for _, k := range keys[kind] {
		if v, ok := row[k]; ok {
			if text, yes := v.(string); yes && utf8.RuneCountInString(text) > 4000 {
				v = string([]rune(text)[:4000])
				out[k+"_truncated"] = true
			}
			out[k] = v
		}
	}
	out["entity_kind"] = kind
	if key, ok := map[string]string{"topics": "topicId", "documents": "docId", "artifacts": "artifactId"}[kind]; ok {
		singular := map[string]string{"topics": "topic", "documents": "document", "artifacts": "artifact"}[kind]
		out["read_ref"] = map[string]any{"tool": "codrive.topic.get", "arguments": map[string]any{"kind": singular, "id": row[key]}}
	}
	out["version"] = AgentVersion(row)
	return out
}
func (s *Service) AgentGet(ctx context.Context, user, kind, id string) (map[string]any, error) {
	return s.AgentGetRange(ctx, user, kind, id, 0, 4000, "")
}
func (s *Service) AgentGetRange(ctx context.Context, user, kind, id string, offset, limit int, expected string) (map[string]any, error) {
	if limit == 0 {
		limit = 4000
	}
	if offset < 0 || limit < 1 || limit > 4000 {
		return nil, ErrAgentValidation
	}
	row, e := s.agentReadRaw(ctx, user, kind, id)
	if e != nil {
		return nil, e
	}
	if expected != "" && expected != AgentVersion(row) {
		return nil, repo.ErrAgentTopicConflict
	}
	out := projectAgentTopic(kind, row)
	if kind == "documents" {
		text, _ := row["content"].(string)
		runes := []rune(text)
		if offset > len(runes) {
			return nil, ErrAgentValidation
		}
		end := offset + limit
		if end > len(runes) {
			end = len(runes)
		}
		out["content"] = string(runes[offset:end])
		out["content_truncated"] = offset > 0 || end < len(runes)
		out["content_range"] = map[string]any{"offset": offset, "end": end, "total": len(runes), "has_more": end < len(runes), "next_offset": end}
	}
	return out, nil
}

type agentPageCursor struct {
	Binding string `json:"b"`
	After   string `json:"a"`
}

func (s *Service) AgentPage(ctx context.Context, user, kind, scope, parent, cursor string, limit int) (map[string]any, error) {
	if e := s.agentReady(); e != nil {
		return nil, e
	}
	if limit == 0 {
		limit = 10
	}
	if limit < 1 || limit > 100 {
		return nil, ErrAgentValidation
	}
	f := bson.M{}
	switch kind {
	case "rooms":
		if scope != "" || parent != "" {
			return nil, ErrAgentValidation
		}
		f["$or"] = bson.A{bson.M{"ownerId": user}, bson.M{"collaborators.userId": user}}
	case "topics":
		if _, e := s.getRoomFor(ctx, user, scope); e != nil {
			return nil, e
		}
		f["roomId"] = scope
	case "messages", "documents", "artifacts":
		if _, _, e := s.getThreadFor(ctx, user, scope); e != nil {
			return nil, e
		}
		f["topicId"] = scope
		if kind == "messages" {
			f["parentMessageId"] = nil
			if parent != "" {
				p, e := s.agentReadRaw(ctx, user, "messages", parent)
				if e != nil {
					return nil, e
				}
				if p["topicId"] != scope {
					return nil, ErrAgentValidation
				}
				f["parentMessageId"] = parent
			}
		}
		if kind == "documents" || kind == "artifacts" {
			owner := "createdByUserId"
			if kind == "artifacts" {
				owner = "ownerUserId"
			}
			f["$or"] = bson.A{bson.M{"visibility": bson.M{"$ne": "private"}}, bson.M{owner: user}}
		}
	default:
		return nil, ErrAgentValidation
	}
	bindingBytes, _ := json.Marshal([]string{user, kind, scope, parent})
	h := sha256.Sum256(bindingBytes)
	binding := hex.EncodeToString(h[:])
	after := ""
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		var c agentPageCursor
		if e != nil || json.Unmarshal(raw, &c) != nil || c.Binding != binding || len(c.After) > 128 {
			return nil, ErrAgentValidation
		}
		after = c.After
	}
	rows, e := s.svc.AgentTopicRepo.Page(ctx, kind, f, after, limit+1)
	if e != nil {
		return nil, e
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := []map[string]any{}
	for _, r := range rows {
		out = append(out, projectAgentTopic(kind, r))
	}
	next := ""
	if more && len(rows) > 0 {
		keys := map[string]string{"rooms": "roomId", "topics": "topicId", "messages": "messageId", "documents": "docId", "artifacts": "artifactId"}
		last, _ := rows[len(rows)-1][keys[kind]].(string)
		raw, _ := json.Marshal(agentPageCursor{binding, last})
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	return map[string]any{"items": out, "has_more": more, "next_cursor": next, "order": "immutable_id_asc", "content_limit": 2000}, nil
}
func (s *Service) AgentValidate(ctx context.Context, user string, a AgentMutation) error {
	if e := s.agentReady(); e != nil {
		return e
	}
	if user == "" || agentKind(a.Kind) == "" || len(a.Fields) == 0 {
		return ErrAgentValidation
	}
	if a.Kind == "topic" && a.ID == "" {
		if _, e := s.getRoomFor(ctx, user, a.RoomID); e != nil {
			return e
		}
	} else {
		if _, _, e := s.getThreadFor(ctx, user, a.TopicID); e != nil {
			return e
		}
	}
	allowed := map[string]bool{}
	switch a.Kind {
	case "topic":
		allowed = map[string]bool{"title": true, "summary": true, "status": true}
	case "document":
		allowed = map[string]bool{"title": true, "content": true, "deliverableType": true}
	case "message":
		allowed = map[string]bool{"content": true, "parentMessageId": true}
	}
	for k, v := range a.Fields {
		if !allowed[k] || len(v) > 65536 || k == "title" && (strings.TrimSpace(v) == "" || utf8.RuneCountInString(v) > 200) {
			return ErrAgentValidation
		}
	}
	if status, ok := a.Fields["status"]; ok && status != "active" && status != "archived" {
		return ErrAgentValidation
	}
	if a.ID != "" {
		if a.Kind == "message" || a.ExpectedVersion == "" {
			return ErrAgentValidation
		}
		row, e := s.agentReadRaw(ctx, user, agentKind(a.Kind), a.ID)
		if e != nil {
			return e
		}
		if row["topicId"] != a.TopicID {
			return ErrAgentValidation
		}
	} else {
		if a.ExpectedVersion != "" {
			return ErrAgentValidation
		}
		if a.Kind != "message" && strings.TrimSpace(a.Fields["title"]) == "" || a.Kind == "message" && strings.TrimSpace(a.Fields["content"]) == "" {
			return ErrAgentValidation
		}
	}
	if parent := a.Fields["parentMessageId"]; parent != "" {
		r, e := s.agentReadRaw(ctx, user, "messages", parent)
		if e != nil {
			return e
		}
		if r["topicId"] != a.TopicID || r["parentMessageId"] != nil {
			return ErrAgentValidation
		}
	}
	return nil
}
func (s *Service) AgentReconcile(ctx context.Context, user string, a AgentMutation, op string) (map[string]any, error) {
	if e := s.AgentValidate(ctx, user, a); e != nil {
		return nil, e
	}
	row, e := s.svc.AgentTopicRepo.FindOperation(ctx, agentKind(a.Kind), op)
	if e != nil {
		return nil, e
	}
	return agentMutationResult(a.Kind, row), nil
}
func agentMutationResult(kind string, row bson.M) map[string]any {
	key := map[string]string{"topic": "topicId", "document": "docId", "message": "messageId"}[kind]
	return map[string]any{"id": row[key], "kind": kind, "topic_id": row["topicId"], "room_id": row["roomId"], "version": AgentVersion(row), "orchestration_started": false, "notification_delivery": "not_requested"}
}

// AgentSave records human-authored discussion without SendMessage's round/plan creation.
// ACL/provider/agent configuration fields are deliberately outside this adapter.
func (s *Service) AgentSave(ctx context.Context, user string, a AgentMutation, op string) (map[string]any, error) {
	if e := s.AgentValidate(ctx, user, a); e != nil {
		return nil, e
	}
	kind := agentKind(a.Kind)
	set := bson.M{}
	for k, v := range a.Fields {
		set[k] = v
	}
	var row bson.M
	var e error
	if a.ID != "" {
		current, err := s.agentReadRaw(ctx, user, kind, a.ID)
		if err != nil {
			return nil, err
		}
		if AgentVersion(current) != a.ExpectedVersion {
			return nil, repo.ErrAgentTopicConflict
		}
		expected := bson.M{"updatedAt": current["updatedAt"]}
		if a.Kind == "document" {
			expected["version"] = current["version"]
			for _, k := range []string{"content", "title", "visibility", "createdByUserId", "deliverableType"} {
				v, ok := current[k]
				if ok {
					expected[k] = v
				} else {
					expected[k] = nil
				}
			}
			set["humanEdited"] = true
		} else {
			for _, k := range []string{"title", "summary", "status"} {
				v, ok := current[k]
				if ok {
					expected[k] = v
				} else {
					expected[k] = nil
				}
			}
		}
		row, e = s.svc.AgentTopicRepo.Patch(ctx, kind, a.ID, expected, set, op)
	} else {
		prefix := map[string]string{"topic": "top_", "document": "doc_", "message": "msg_"}[a.Kind]
		h := sha256.Sum256([]byte(op))
		id := prefix + hex.EncodeToString(h[:16])
		roomID := a.RoomID
		if a.Kind != "topic" {
			thread, _, err := s.getThreadFor(ctx, user, a.TopicID)
			if err != nil {
				return nil, err
			}
			roomID = thread.RoomID
			set["topicId"] = a.TopicID
		}
		set["roomId"] = roomID
		switch a.Kind {
		case "topic":
			room, err := s.getRoomFor(ctx, user, roomID)
			if err != nil {
				return nil, err
			}
			set["topicId"] = id
			if _, ok := set["status"]; !ok {
				set["status"] = "active"
			}
			set["provider"] = resolveProvider("", room.DefaultProvider)
			set["messageCount"] = 0
		case "document":
			set["docId"] = id
			set["visibility"] = "shared"
			set["createdByUserId"] = user
			set["version"] = 1
			set["humanEdited"] = true
		case "message":
			set["messageId"] = id
			set["role"] = "user"
			set["authorUserId"] = user
			set["authorName"] = s.displayNameForUser(ctx, user)
			set["status"] = "completed"
			if set["parentMessageId"] == nil || set["parentMessageId"] == "" {
				set["parentMessageId"] = nil
			}
			set["toolCalls"] = bson.A{}
			set["reactions"] = bson.A{}
		}
		row, e = s.svc.AgentTopicRepo.Insert(ctx, kind, id, set, op)
		if e == nil && a.Kind == "topic" {
			_ = s.svc.RoomRepo.IncTopicCount(ctx, roomID, 1)
		}
	}
	if e != nil {
		return nil, e
	}
	result := agentMutationResult(a.Kind, row)
	if a.Kind == "message" {
		counterState := "updated"
		if parent, _ := a.Fields["parentMessageId"]; parent != "" {
			if s.svc.TopicMessageRepo == nil {
				counterState = "unknown"
			} else if n, last, e := s.svc.TopicMessageRepo.BumpReplyMeta(ctx, parent); e != nil {
				counterState = "unknown"
			} else {
				s.emit(a.TopicID, map[string]any{"type": "thread.reply_meta", "topicId": a.TopicID, "parentMessageId": parent, "replyCount": n, "lastReplyAt": msPtr(last)})
			}
		} else {
			if e := s.svc.ThreadRepo.IncrementStats(ctx, a.TopicID, 1, 0, 0); e != nil {
				counterState = "unknown"
			}
		}
		if e := s.svc.RoomRepo.TouchActivity(ctx, row["roomId"].(string)); e != nil {
			counterState = "unknown"
		}
		result["counter_update"] = counterState
		event := map[string]any{"type": "message.appended", "topicId": a.TopicID, "messageId": row["messageId"], "role": "user", "content": a.Fields["content"], "status": "completed", "at": nowMs()}
		if parent := a.Fields["parentMessageId"]; parent != "" {
			event["parentMessageId"] = parent
		}
		s.emit(a.TopicID, event)
	}
	if a.Kind == "document" {
		s.emit(a.TopicID, map[string]any{"type": "document.changed", "topicId": a.TopicID, "action": "saved", "docId": row["docId"]})
	}
	return result, nil
}
