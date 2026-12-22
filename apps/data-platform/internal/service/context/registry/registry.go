package registry

import (
	"fmt"
	"sync"

	"gateai_aicp/apps/data-platform/internal/service/context/handler"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type Registry struct {
	mu      sync.RWMutex
	loaders map[contextv1.ObjectType]handler.FileSourceLoader
}

func New() *Registry {
	return &Registry{loaders: make(map[contextv1.ObjectType]handler.FileSourceLoader)}
}

func (r *Registry) Register(item handler.FileSourceLoader) error {
	if item == nil || !item.ObjectType().Valid() {
		return fmt.Errorf("valid Context file source type is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.loaders[item.ObjectType()]; exists {
		return fmt.Errorf("Context file source %q is already registered", item.ObjectType())
	}
	r.loaders[item.ObjectType()] = item
	return nil
}

func (r *Registry) Get(objectType contextv1.ObjectType) (handler.FileSourceLoader, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	item, ok := r.loaders[objectType]
	return item, ok
}

func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.loaders)
}
