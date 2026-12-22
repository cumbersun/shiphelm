package providersetup

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

type operation struct {
	cancel context.CancelFunc
	prompt *AuthorizationPrompt
}
type Manager struct {
	config        Config
	store         *Store
	mu            sync.Mutex
	active        map[string]*operation
	closed        bool
	workers       sync.WaitGroup
	blocked       map[string]bool
	invalidated   map[string]string
	changePending bool
}

func New(config Config, store *Store) (*Manager, error) {
	if config.Scope == "" || store == nil {
		return nil, setupError("invalid_setup_config")
	}
	if config.CheckTimeout <= 0 {
		config.CheckTimeout = 15 * time.Second
	}
	if config.OperationTimeout <= 0 {
		config.OperationTimeout = 15 * time.Minute
	}
	blocked, err := store.recoverProcesses(config.Scope)
	if err != nil {
		return nil, err
	}
	for name := range blocked {
		// Keep execution admission closed until an unverified old process exits
		// and a later restart can safely reconcile it.
		if config.Acquire != nil {
			if _, err = config.Acquire(name); err != nil {
				return nil, err
			}
		}
	}
	if err := store.recover(config.Scope); err != nil {
		return nil, err
	}
	return &Manager{config: config, store: store, active: map[string]*operation{}, blocked: blocked, invalidated: map[string]string{}}, nil
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, op := range m.active {
		op.cancel()
	}
	m.mu.Unlock()
	m.workers.Wait()
}
func (m *Manager) Snapshot(provider string) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.config.Drivers[provider] == nil {
		return Snapshot{}, setupError("unsupported_provider")
	}
	p, err := m.store.readProfile(m.config.Scope, provider)
	if err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{Provider: provider, Revision: p.Revision, Installation: Installation{State: "unknown"}, Authentication: p.Authentication, Readiness: "unknown", NextAction: "check", ErrorCode: p.ErrorCode}
	if m.blocked[provider] {
		s.ErrorCode = "process_recovery_required"
		s.NextAction = ""
		s.Authentication.State = "unknown"
		return s, nil
	}
	if reason := m.invalidated[provider]; reason != "" {
		s.Authentication.State = "unknown"
		p.Authentication.State = "unknown"
		s.ErrorCode = reason
	}
	if p.Runtime.BinaryPath != "" {
		s.Installation = Installation{State: "installed", Source: p.Runtime.Source, Version: p.Runtime.Version}
	}
	if validator, ok := m.config.Drivers[provider].(interface{ ValidateRuntime(Runtime) error }); ok && p.Runtime.BinaryPath != "" {
		if validationErr := validator.ValidateRuntime(p.Runtime); validationErr != nil {
			s.Installation.State = "unknown"
			s.Authentication.State = "unknown"
			p.Authentication.State = "unknown"
			s.ErrorCode = ErrorCode(validationErr)
			if errors.Is(validationErr, ErrNotInstalled) {
				s.Installation.State = "not_installed"
				s.Readiness = "action_required"
				s.NextAction = "prepare"
			}
		}
	}
	if p.ErrorCode == "not_installed" || p.ErrorCode == "unsupported_cli_version" {
		s.Installation.State = "not_installed"
		s.Readiness = "action_required"
		s.NextAction = "prepare"
	}
	if p.Runtime.BinaryPath != "" {
		switch p.Authentication.State {
		case "authenticated", "not_required":
			s.Readiness = "ready"
			s.NextAction = ""
		case "login_required", "expired":
			s.Readiness = "action_required"
			s.NextAction = "login"
		}
	}
	if j, err := m.store.active(m.config.Scope, provider); err == nil {
		m.addPrompt(&j)
		s.Job = &j
		s.Readiness = "preparing"
		s.NextAction = ""
	} else if ErrorCode(err) != "job_not_found" {
		return Snapshot{}, err
	} else if latest, latestErr := m.store.latest(m.config.Scope, provider); latestErr == nil {
		s.Job = &latest
	}
	return s, nil
}
func (m *Manager) addPrompt(j *Job) {
	if op := m.active[j.ID]; op != nil && op.prompt != nil {
		p := *op.prompt
		j.Authorization = &p
	}
}
func (m *Manager) Job(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.store.job(m.config.Scope, id)
	if err == nil {
		m.addPrompt(&j)
	}
	return j, err
}
func (m *Manager) Start(provider, action, requestID string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Job{}, setupError("setup_unavailable")
	}
	if m.blocked[provider] {
		return Job{}, setupError("process_recovery_required")
	}
	if _, err := uuid.Parse(requestID); err != nil || (action != "prepare" && action != "check" && action != "login") {
		return Job{}, setupError("invalid_request")
	}
	driver := m.config.Drivers[provider]
	if driver == nil {
		return Job{}, setupError("unsupported_provider")
	}
	if j, err := m.store.request(m.config.Scope, provider, requestID); err == nil {
		if j.Action != action {
			return Job{}, setupError("request_conflict")
		}
		m.addPrompt(&j)
		return j, nil
	} else if ErrorCode(err) != "job_not_found" {
		return Job{}, err
	}
	if _, err := m.store.active(m.config.Scope, provider); err == nil {
		return Job{}, setupError("operation_in_progress")
	} else if ErrorCode(err) != "job_not_found" {
		return Job{}, err
	}
	if m.config.Online == nil || !m.config.Online() {
		return Job{}, setupError("platform_offline")
	}
	release := func() {}
	if m.config.Acquire != nil {
		var err error
		release, err = m.config.Acquire(provider)
		if err != nil {
			return Job{}, setupError("provider_busy")
		}
	}
	timeout := m.config.OperationTimeout
	if action == "check" {
		timeout = m.config.CheckTimeout
	}
	now := time.Now().UTC()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	j := Job{ID: uuid.NewString(), Provider: provider, Action: action, RequestID: requestID, Status: "running", Phase: "detecting", Revision: 1, CreatedAt: now, UpdatedAt: now, Deadline: now.Add(timeout)}
	ctx = context.WithValue(ctx, processJournalKey{}, processJournal{store: m.store, scope: m.config.Scope, job: j.ID, provider: provider})
	if err := m.store.CreateJob(m.config.Scope, j); err != nil {
		cancel()
		release()
		return Job{}, err
	}
	m.active[j.ID] = &operation{cancel: cancel}
	m.workers.Add(1)
	go func() {
		defer m.workers.Done()
		defer cancel()
		m.run(ctx, j, driver)
		release()
		if m.config.Changed != nil {
			m.config.Changed()
		}
	}()
	return j, nil
}
func (m *Manager) Cancel(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.store.job(m.config.Scope, id)
	if err != nil {
		return j, err
	}
	if j.Terminal() || j.Status == "cancelling" {
		return j, nil
	}
	j.Status = "cancelling"
	j.Revision++
	j.UpdatedAt = time.Now().UTC()
	if err = m.store.saveJob(m.config.Scope, j); err != nil {
		return Job{}, err
	}
	if op := m.active[id]; op != nil {
		op.prompt = nil
		op.cancel()
	}
	return j, nil
}
func (m *Manager) progress(id, phase string, prompt *AuthorizationPrompt) {
	m.mu.Lock()
	defer m.mu.Unlock()
	op := m.active[id]
	if op == nil {
		return
	}
	j, err := m.store.job(m.config.Scope, id)
	if err != nil || j.Terminal() || j.Status == "cancelling" {
		return
	}
	j.Phase = phase
	j.Revision++
	j.UpdatedAt = time.Now().UTC()
	if prompt != nil {
		j.Status = "waiting_user"
		p := *prompt
		op.prompt = &p
	} else {
		j.Status = "running"
		op.prompt = nil
	}
	if m.store.saveJob(m.config.Scope, j) != nil {
		op.cancel()
	}
}
func (m *Manager) run(ctx context.Context, j Job, driver Driver) {
	update := func(phase string, prompt *AuthorizationPrompt) { m.progress(j.ID, phase, prompt) }
	p, err := m.store.readProfile(m.config.Scope, j.Provider)
	if err != nil {
		m.finish(j, p, err)
		return
	}
	runtime, err := driver.Discover(ctx, p.Runtime)
	if (errors.Is(err, ErrNotInstalled) || ErrorCode(err) == "unsupported_cli_version") && j.Action == "prepare" {
		update("downloading", nil)
		runtime, err = driver.Install(ctx, update)
	}
	if err != nil {
		p.ErrorCode = ErrorCode(err)
		if errors.Is(err, ErrNotInstalled) {
			p.Runtime = Runtime{}
		}
		p.Authentication = Authentication{State: "unknown"}
		m.finish(j, p, err)
		return
	}
	p.Runtime = runtime
	p.ErrorCode = ""
	p.Revision++
	if j.Action == "login" {
		// Persist the ownership change before the official CLI can write auth.
		if j.Provider == "codex" {
			p.Runtime.AuthStrategy = "managed"
		}
		p.Authentication = Authentication{State: "authenticating", Scope: p.Runtime.AuthStrategy}
		if err = m.store.saveProfile(m.config.Scope, j.Provider, p); err != nil {
			m.finish(j, p, err)
			return
		}
		update("authorizing", nil)
		err = driver.Login(ctx, p.Runtime, update)
	}
	loginErr := err
	update("checking_auth", nil)
	checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.config.CheckTimeout)
	defer cancel()
	// After cancel, read native auth once: cancellation can race successful login.
	p.Authentication, err = driver.Check(checkCtx, p.Runtime)
	if err != nil {
		p.Authentication = Authentication{State: "unknown", Scope: p.Runtime.AuthStrategy, CheckedAt: time.Now().UTC()}
		p.ErrorCode = "auth_probe_failed"
	}
	if loginErr != nil {
		err = loginErr
	} else if ctx.Err() != nil {
		err = ctx.Err()
	} else if err == nil && j.Action == "login" && p.Authentication.State != "authenticated" && p.Authentication.State != "not_required" {
		err = setupError("login_incomplete")
	}
	m.finish(j, p, err)
}
func (m *Manager) finish(j Job, p profile, runErr error) {
	m.mu.Lock()
	current, err := m.store.job(m.config.Scope, j.ID)
	if err == nil && !current.Terminal() {
		p.Revision++
		if p.ErrorCode == "" {
			p.ErrorCode = ErrorCode(runErr)
		}
		if err = m.store.saveProfile(m.config.Scope, j.Provider, p); err != nil {
			runErr = setupError("local_store_unhealthy")
		} else {
			delete(m.invalidated, j.Provider)
		}
		current.Status = "succeeded"
		current.Phase = "completed"
		current.ErrorCode = ErrorCode(runErr)
		current.Revision++
		current.UpdatedAt = time.Now().UTC()
		if runErr != nil {
			current.Status = "failed"
		}
		if current.ErrorCode == "operation_cancelled" {
			current.Status = "cancelled"
		}
		if err = m.store.saveJob(m.config.Scope, current); err != nil { /* Recovered as interrupted after restart; never report success. */
		}
	}
	delete(m.active, j.ID)
	m.mu.Unlock()
}

// Invalidate never receives provider output. A failed Run makes the cached
// native authentication conclusion uncertain until an explicit fresh check.
func (m *Manager) Invalidate(provider string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return setupError("setup_unavailable")
	}
	if m.config.Drivers[provider] == nil {
		return setupError("unsupported_provider")
	}
	p, err := m.store.readProfile(m.config.Scope, provider)
	if err != nil || p.Runtime.BinaryPath == "" {
		return err
	}
	p.Authentication.State = "unknown"
	p.ErrorCode = "execution_state_changed"
	p.Revision++
	m.invalidated[provider] = p.ErrorCode
	err = m.store.saveProfile(m.config.Scope, provider, p)
	if err != nil {
		m.invalidated[provider] = "local_store_unhealthy"
	}
	if m.config.Changed != nil && !m.changePending {
		m.changePending = true
		m.workers.Add(1)
		go func() {
			defer m.workers.Done()
			m.config.Changed()
			m.mu.Lock()
			m.changePending = false
			m.mu.Unlock()
		}()
	}
	return err
}
func (m *Manager) ResolveRuntime(provider string) (Runtime, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.store.readProfile(m.config.Scope, provider)
	if err != nil {
		return Runtime{}, err
	}
	if p.Runtime.BinaryPath == "" {
		return Runtime{}, ErrNotInstalled
	}
	return p.Runtime, nil
}
