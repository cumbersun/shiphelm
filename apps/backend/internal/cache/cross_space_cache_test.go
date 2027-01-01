package cache

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestCrossSpaceCache_GetSetInvalidate(t *testing.T) {
	c := NewCrossSpaceCache(nil)

	if got, ok := c.Get("u1"); ok || got != nil {
		t.Fatalf("expected miss on empty cache, got (%v, %v)", got, ok)
	}

	want := []string{"space-a", "space-b"}
	c.Set("u1", want)

	got, ok := c.Get("u1")
	if !ok {
		t.Fatalf("expected cache hit after Set")
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	c.Invalidate("u1")
	if got, ok := c.Get("u1"); ok || got != nil {
		t.Fatalf("expected miss after Invalidate, got (%v, %v)", got, ok)
	}
}

func TestCrossSpaceCache_ExpiredEviction(t *testing.T) {
	c := NewCrossSpaceCache(nil)

	c.mu.Lock()
	c.data["expired-user"] = crossSpaceEntry{
		spaceIDs: []string{"space-old"},
		expires:  time.Now().Add(-time.Second),
	}
	c.mu.Unlock()

	if got, ok := c.Get("expired-user"); ok || got != nil {
		t.Fatalf("expected miss for expired entry, got (%v, %v)", got, ok)
	}

	c.mu.RLock()
	_, stillExists := c.data["expired-user"]
	c.mu.RUnlock()
	if stillExists {
		t.Fatalf("expected expired entry to be deleted from map")
	}
}

func TestCrossSpaceCache_ConcurrentReadWriteAndExpiration(t *testing.T) {
	c := NewCrossSpaceCache(nil)

	const (
		numKeys    = 16
		readers    = 16
		writers    = 6
		expirers   = 4
		iterations = 200
	)

	keys := make([]string, numKeys)
	for i := range numKeys {
		keys[i] = fmt.Sprintf("user-%d", i)
		c.Set(keys[i], []string{fmt.Sprintf("space-%d", i)})
	}

	var wg sync.WaitGroup

	// Concurrent readers (exercise RLock fast path + expired double-check path)
	for r := range readers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iterations {
				k := keys[(id+i)%numKeys]
				_, _ = c.Get(k)
			}
		}(r)
	}

	// Concurrent writers and invalidators
	for w := range writers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iterations {
				k := keys[(id+i)%numKeys]
				if i%3 == 0 {
					c.Invalidate(k)
				} else {
					c.Set(k, []string{fmt.Sprintf("space-%d-%d", id, i)})
				}
			}
		}(w)
	}

	// Concurrent expired-entry injectors to stress RLock -> Lock upgrade path
	for e := range expirers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iterations {
				k := keys[(id+i)%numKeys]
				c.mu.Lock()
				c.data[k] = crossSpaceEntry{
					spaceIDs: []string{"stale"},
					expires:  time.Now().Add(-time.Millisecond),
				}
				c.mu.Unlock()
			}
		}(e)
	}

	wg.Wait()
}

func TestCrossSpaceCache_QuerySpaceIDs_EdgeCases(t *testing.T) {
	c := NewCrossSpaceCache(nil)

	if got := c.QuerySpaceIDs(context.Background(), nil); len(got) != 0 {
		t.Fatalf("expected empty slice for nil business IDs, got %v", got)
	}
	if got := c.QuerySpaceIDs(context.Background(), []string{"biz-1"}); len(got) != 0 {
		t.Fatalf("expected empty slice for nil db, got %v", got)
	}

	k1 := bizIDsKey([]string{"b", "a", "c"})
	k2 := bizIDsKey([]string{"c", "a", "b"})
	if k1 != k2 || k1 != "a|b|c" {
		t.Fatalf("expected stable key a|b|c, got k1=%q k2=%q", k1, k2)
	}
}
