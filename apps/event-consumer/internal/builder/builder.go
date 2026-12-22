package builder

import (
	"context"
	"fmt"
	"sync"

	"gorm.io/gorm"
)

// BuilderContext provides DB access and shared caches to builders.
type BuilderContext struct {
	DB *gorm.DB

	mu            sync.RWMutex
	userNameCache map[string]string
}

// NewBuilderContext creates a BuilderContext.
func NewBuilderContext(db *gorm.DB) *BuilderContext {
	return &BuilderContext{
		DB:            db,
		userNameCache: make(map[string]string),
	}
}

// ResolveUserNames batch-resolves user IDs to display names.
// Uses bctx's cache to avoid repeat queries within the same event batch.
func (bctx *BuilderContext) ResolveUserNames(userIDs []string) map[string]string {
	if len(userIDs) == 0 {
		return map[string]string{}
	}

	// Deduplicate and find missing.
	seen := make(map[string]bool)
	var missing []string

	bctx.mu.RLock()
	for _, id := range userIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if _, ok := bctx.userNameCache[id]; !ok {
			missing = append(missing, id)
		}
	}
	bctx.mu.RUnlock()

	if len(missing) > 0 {
		type row struct {
			ID          string
			DisplayName string
		}
		var rows []row
		bctx.DB.Table("users").
			Select("id, username AS display_name").
			Where("id IN ? AND deleted_at IS NULL", missing).
			Find(&rows)

		bctx.mu.Lock()
		for _, r := range rows {
			bctx.userNameCache[r.ID] = r.DisplayName
		}
		bctx.mu.Unlock()
	}

	result := make(map[string]string)
	bctx.mu.RLock()
	for _, id := range userIDs {
		if id != "" {
			result[id] = bctx.userNameCache[id]
		}
	}
	bctx.mu.RUnlock()
	return result
}

// PayloadBuilderFunc builds a complete payload for a resource.
// bctx provides DB access and shared helpers.
// basePayload already contains columns/lookups/objects from declarative extraction.
// The builder ADDS or OVERRIDES complex fields.
type PayloadBuilderFunc func(ctx context.Context, bctx *BuilderContext, resourceID string, eventType string, basePayload map[string]any) (map[string]any, error)

var (
	builders = make(map[string]PayloadBuilderFunc)
	mu       sync.RWMutex
)

// Register registers a custom builder for a resource.
func Register(name string, fn PayloadBuilderFunc) {
	mu.Lock()
	defer mu.Unlock()
	builders[name] = fn
}

// Get returns the builder for a resource, or nil if not registered.
func Get(name string) PayloadBuilderFunc {
	mu.RLock()
	defer mu.RUnlock()
	return builders[name]
}

// Build calls the registered builder for the resource.
// Returns an error when a configured builder is not registered.
func Build(ctx context.Context, bctx *BuilderContext, resourceName, resourceID, eventType string, basePayload map[string]any) (map[string]any, error) {
	fn := Get(resourceName)
	if fn == nil {
		return nil, fmt.Errorf("builder %q is not registered", resourceName)
	}
	result, err := fn(ctx, bctx, resourceID, eventType, basePayload)
	if err != nil {
		return nil, fmt.Errorf("builder %q: %w", resourceName, err)
	}
	return result, nil
}
