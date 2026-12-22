package handler

import (
	"encoding/base64"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
)

const (
	workbenchMentionsMaxLimit   = 100
	workbenchMentionAuthorReply = "reply"
	workbenchMentionAuthorAbee  = "abee"
)

var errInvalidWorkbenchMentionsQuery = errors.New("invalid workbench mentions query")

// workbenchMentionCursor points at the last message already returned; the next
// page starts strictly after it in (at desc, id desc) order.
type workbenchMentionCursor struct {
	At time.Time
	ID string
}

// workbenchMentionsQuery is optional: Limit 0 keeps the legacy full response.
type workbenchMentionsQuery struct {
	Limit  int
	Cursor *workbenchMentionCursor
	Author string
}

type workbenchMentionPage struct {
	Postgres    []workbench.MentionDTO
	Activity    []logic.ActivityMentionInboxItem
	UnreadCount int
	NextCursor  string
	HasMore     bool
	order       []string
}

type workbenchMentionEntry struct {
	at       time.Time
	id       string
	read     bool
	abee     bool
	postgres *workbench.MentionDTO
	activity *logic.ActivityMentionInboxItem
}

func parseWorkbenchMentionsQuery(r *http.Request) (workbenchMentionsQuery, error) {
	values := r.URL.Query()
	query := workbenchMentionsQuery{}
	if raw := strings.TrimSpace(values.Get("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit <= 0 {
			return query, errInvalidWorkbenchMentionsQuery
		}
		query.Limit = min(limit, workbenchMentionsMaxLimit)
	}
	switch author := strings.TrimSpace(values.Get("author")); author {
	case "", "all":
	case workbenchMentionAuthorReply, workbenchMentionAuthorAbee:
		query.Author = author
	default:
		return query, errInvalidWorkbenchMentionsQuery
	}
	if raw := strings.TrimSpace(values.Get("cursor")); raw != "" {
		cursor, err := decodeWorkbenchMentionCursor(raw)
		if err != nil {
			return query, err
		}
		query.Cursor = cursor
	}
	return query, nil
}

func encodeWorkbenchMentionCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeWorkbenchMentionCursor(raw string) (*workbenchMentionCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, errInvalidWorkbenchMentionsQuery
	}
	at, id, found := strings.Cut(string(decoded), "|")
	if !found || id == "" {
		return nil, errInvalidWorkbenchMentionsQuery
	}
	parsed, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, errInvalidWorkbenchMentionsQuery
	}
	return &workbenchMentionCursor{At: parsed, ID: id}, nil
}

// Same rule as the frontend isAbeeActor: Abee comments are authored by the
// virtual `abee` account.
func isWorkbenchAbeeAuthor(id, name string) bool {
	return strings.EqualFold(strings.TrimSpace(id), "abee") || strings.EqualFold(strings.TrimSpace(name), "abee")
}

func newerWorkbenchMention(left, right workbenchMentionEntry) bool {
	if !left.at.Equal(right.at) {
		return left.at.After(right.at)
	}
	return left.id > right.id
}

// pageWorkbenchMentions orders visible PostgreSQL and Activity messages, applies
// the author filter and cursor, and returns only the page slice so callers hydrate
// just those Activity items. UnreadCount always covers every visible message.
func pageWorkbenchMentions(postgres []workbench.MentionDTO, activity []logic.ActivityMentionInboxItem, visible map[string]bool, query workbenchMentionsQuery) workbenchMentionPage {
	entries := make([]workbenchMentionEntry, 0, len(postgres)+len(activity))
	seen := make(map[string]struct{}, len(postgres)+len(activity))
	for i := range postgres {
		item := &postgres[i]
		at, _ := time.Parse(time.RFC3339Nano, item.At)
		seen[item.ID] = struct{}{}
		entries = append(entries, workbenchMentionEntry{at: at, id: item.ID, read: item.Read, abee: isWorkbenchAbeeAuthor(item.Author.ID, item.Author.Name), postgres: item})
	}
	for i := range activity {
		item := &activity[i]
		if item.ID == "" || item.ObjectID == "" || !visible[activityMentionObjectKey(item.ObjectType, item.ObjectID)] {
			continue
		}
		if _, exists := seen[item.ID]; exists {
			continue
		}
		seen[item.ID] = struct{}{}
		entries = append(entries, workbenchMentionEntry{at: item.OccurredAt.UTC(), id: item.ID, read: item.Read, abee: isWorkbenchAbeeAuthor(item.AuthorID, item.AuthorName), activity: item})
	}
	sort.SliceStable(entries, func(i, j int) bool { return newerWorkbenchMention(entries[i], entries[j]) })

	page := workbenchMentionPage{Postgres: []workbench.MentionDTO{}, Activity: []logic.ActivityMentionInboxItem{}}
	matched := make([]workbenchMentionEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.read {
			page.UnreadCount++
		}
		if query.Author == workbenchMentionAuthorAbee && !entry.abee || query.Author == workbenchMentionAuthorReply && entry.abee {
			continue
		}
		if query.Cursor != nil && !newerWorkbenchMention(workbenchMentionEntry{at: query.Cursor.At, id: query.Cursor.ID}, entry) {
			continue
		}
		matched = append(matched, entry)
	}
	if query.Limit > 0 && len(matched) > query.Limit {
		matched = matched[:query.Limit]
		last := matched[len(matched)-1]
		page.HasMore = true
		page.NextCursor = encodeWorkbenchMentionCursor(last.at, last.id)
	}
	for _, entry := range matched {
		page.order = append(page.order, entry.id)
		if entry.postgres != nil {
			page.Postgres = append(page.Postgres, *entry.postgres)
		} else {
			page.Activity = append(page.Activity, *entry.activity)
		}
	}
	return page
}
