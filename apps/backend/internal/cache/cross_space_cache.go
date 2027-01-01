package cache

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const CrossSpaceCacheTTL = 60 * time.Second

type crossSpaceEntry struct {
	spaceIDs []string
	expires  time.Time
}

// CrossSpaceCache 用户跨空间权限缓存（60s TTL）。
type CrossSpaceCache struct {
	mu   sync.RWMutex
	data map[string]crossSpaceEntry
	db   *gorm.DB
}

func NewCrossSpaceCache(db *gorm.DB) *CrossSpaceCache {
	return &CrossSpaceCache{
		data: make(map[string]crossSpaceEntry),
		db:   db,
	}
}

// Get 获取缓存，未命中或过期返回 false。
func (c *CrossSpaceCache) Get(userID string) ([]string, bool) {
	c.mu.RLock()
	entry, ok := c.data[userID]
	if !ok {
		c.mu.RUnlock()
		return nil, false
	}
	if !time.Now().After(entry.expires) {
		spaceIDs := entry.spaceIDs
		c.mu.RUnlock()
		return spaceIDs, true
	}
	c.mu.RUnlock()

	// 过期项释放读锁后升级写锁二次校验并删除，避免 RLock 下写 map 引发并发 panic，
	// 同时防止并发 Set 刚刷新的新值被误删。
	c.mu.Lock()
	defer c.mu.Unlock()
	if latest, exists := c.data[userID]; exists {
		if !time.Now().After(latest.expires) {
			return latest.spaceIDs, true
		}
		delete(c.data, userID)
	}
	return nil, false
}

// Set 写入缓存（60s TTL）。
func (c *CrossSpaceCache) Set(userID string, spaceIDs []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[userID] = crossSpaceEntry{
		spaceIDs: spaceIDs,
		expires:  time.Now().Add(CrossSpaceCacheTTL),
	}
}

// Invalidate 清除指定用户的缓存。
func (c *CrossSpaceCache) Invalidate(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, userID)
}

// QuerySpaceIDs 查询用户因跨空间业务线而有权访问的空间 ID。
// authorizedBusinessIDs 由调用方传入的用户有权访问的业务线 ID 列表（应已包含子业务线）。
func (c *CrossSpaceCache) QuerySpaceIDs(ctx context.Context, authorizedBusinessIDs []string) []string {
	if c.db == nil || len(authorizedBusinessIDs) == 0 {
		return []string{}
	}

	// 用 authorizedBusinessIDs 的排序摘要作为缓存 key，保证相同输入命中缓存。
	key := bizIDsKey(authorizedBusinessIDs)

	// 读缓存
	if spaceIDs, ok := c.Get(key); ok {
		log.Printf("[CrossSpaceCache] cache hit, key=%s,spaces=%d", key, len(spaceIDs))
		return spaceIDs
	}

	// 未命中，查库
	log.Printf("[CrossSpaceCache] cache miss,key=%s,querying db,bizCount=%d", key, len(authorizedBusinessIDs))
	spaceIDs := c.queryCrossSpaceSpaceIDs(ctx, authorizedBusinessIDs)

	out := make([]string, 0, len(spaceIDs))
	for _, id := range spaceIDs {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}

	// 写缓存
	log.Printf("[CrossSpaceCache] cache set,key=%s,spaces=%d", key, len(out))
	c.Set(key, out)
	return out
}

// bizIDsKey 将业务线 ID 列表转为稳定的缓存 key（排序后拼接）。
func bizIDsKey(ids []string) string {
	sorted := make([]string, len(ids))
	copy(sorted, ids)
	slices.Sort(sorted)
	return strings.Join(sorted, "|")
}

func (c *CrossSpaceCache) queryCrossSpaceSpaceIDs(ctx context.Context, userBizIDs []string) []string {
	var spaceIDs []string
	err := c.db.WithContext(ctx).Raw(`
		SELECT DISTINCT p.space_id::text
		FROM space_business sb
		JOIN requirements r ON (
		    r.business_id::text = sb.business_id::text
		    OR r.lead_business_id::text = sb.business_id::text
		    OR EXISTS (
		        SELECT 1 FROM requirement_business rb
		        WHERE rb.requirement_id = r.id AND rb.business_id::text = sb.business_id::text
		    )
		)
		LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
		WHERE sb.business_id::text = ANY($1)
		  AND sb.deleted_at IS NULL
		  AND r.deleted_at IS NULL
		  AND p.space_id::text IS NOT NULL
		  AND p.space_id::text != sb.space_id::text
	`, userBizIDs).Scan(&spaceIDs).Error
	if err != nil {
		log.Printf("[CrossSpaceCache] db query error: %v", err)
		return []string{}
	}
	return spaceIDs
}
