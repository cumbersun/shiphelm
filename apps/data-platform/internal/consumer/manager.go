package consumer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
)

type Manager struct {
	mu        sync.RWMutex
	consumers []Consumer
	byName    map[string]Consumer
	started   bool
}

func NewManager() *Manager {
	return &Manager{byName: make(map[string]Consumer)}
}

func (m *Manager) Register(item Consumer) error {
	if item == nil || item.Name() == "" {
		return fmt.Errorf("consumer name is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return fmt.Errorf("cannot register consumer %q after manager start", item.Name())
	}
	if _, exists := m.byName[item.Name()]; exists {
		return fmt.Errorf("consumer %q is already registered", item.Name())
	}
	m.byName[item.Name()] = item
	m.consumers = append(m.consumers, item)
	return nil
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return nil
	}
	m.started = true
	items := slices.Clone(m.consumers)
	m.mu.Unlock()

	started := make([]Consumer, 0, len(items))
	for _, item := range items {
		if err := item.Start(ctx); err != nil {
			for index := len(started) - 1; index >= 0; index-- {
				_ = started[index].Stop(context.Background())
			}
			m.mu.Lock()
			m.started = false
			m.mu.Unlock()
			return fmt.Errorf("start consumer %s: %w", item.Name(), err)
		}
		started = append(started, item)
	}
	return nil
}

func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return nil
	}
	m.started = false
	items := slices.Clone(m.consumers)
	m.mu.Unlock()

	var stopErr error
	for index := len(items) - 1; index >= 0; index-- {
		if err := items[index].Stop(ctx); err != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("stop consumer %s: %w", items[index].Name(), err))
		}
	}
	return stopErr
}

func (m *Manager) Ready(ctx context.Context) error {
	m.mu.RLock()
	started := m.started
	items := slices.Clone(m.consumers)
	m.mu.RUnlock()
	if !started {
		return fmt.Errorf("consumer manager is not started")
	}
	for _, item := range items {
		if err := item.Ready(ctx); err != nil {
			return fmt.Errorf("consumer %s is not ready: %w", item.Name(), err)
		}
	}
	return nil
}

func (m *Manager) Names() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.consumers))
	for _, item := range m.consumers {
		names = append(names, item.Name())
	}
	return names
}
