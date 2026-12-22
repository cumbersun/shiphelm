package logic

import (
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type abeeTodoRestrictedOptions struct {
	pages    *abeeTodoRestrictedPages
	profiles larkabee.LarkUserProfileLookup
}
type abeeTodoRestrictedPage struct {
	messageID, content, msgType, cursor string
	plan                                abeeTodoRestrictedPlan
	expires                             time.Time
}

// Ephemeral read-only continuations, scoped to app/actor/chat. Restart/expiry
// requires a new query; this is never an authority or task-status cache.
type abeeTodoRestrictedPages struct {
	mu    sync.Mutex
	items map[string]abeeTodoRestrictedPage
}

func (s *abeeTodoRestrictedPages) get(key string, now time.Time) (abeeTodoRestrictedPage, bool) {
	if s == nil {
		return abeeTodoRestrictedPage{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.items[key]
	return p, ok && now.Before(p.expires)
}
func (s *abeeTodoRestrictedPages) put(key string, p abeeTodoRestrictedPage) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = map[string]abeeTodoRestrictedPage{}
	}
	for k, v := range s.items {
		if time.Now().After(v.expires) {
			delete(s.items, k)
		}
	}
	if len(s.items) >= 4096 {
		for k := range s.items {
			delete(s.items, k)
			break
		}
	}
	if p.cursor == "" {
		delete(s.items, key)
	} else {
		s.items[key] = p
	}
}
