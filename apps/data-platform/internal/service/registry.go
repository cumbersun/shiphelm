package service

import (
	"context"
	"fmt"
	"sync"
)

type Registry struct {
	mu       sync.RWMutex
	services map[string]Service
}

func NewRegistry() *Registry {
	return &Registry{services: make(map[string]Service)}
}

func (r *Registry) Register(item Service) error {
	if item == nil || item.Name() == "" {
		return fmt.Errorf("service name is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.services[item.Name()]; exists {
		return fmt.Errorf("service %q is already registered", item.Name())
	}
	r.services[item.Name()] = item
	return nil
}

func (r *Registry) Ready(ctx context.Context) error {
	r.mu.RLock()
	items := make([]Service, 0, len(r.services))
	for _, item := range r.services {
		items = append(items, item)
	}
	r.mu.RUnlock()
	for _, item := range items {
		if err := item.Ready(ctx); err != nil {
			return fmt.Errorf("service %s is not ready: %w", item.Name(), err)
		}
	}
	return nil
}
