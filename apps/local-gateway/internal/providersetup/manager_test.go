package providersetup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeDriver struct {
	calls        atomic.Int32
	loginStarted chan struct{}
	wait         bool
	checkErr     error
	authState    string
	missing      bool
}

func (d *fakeDriver) Discover(_ context.Context, previous Runtime) (Runtime, error) {
	if d.missing {
		return Runtime{}, ErrNotInstalled
	}
	if previous.BinaryPath != "" {
		return previous, nil
	}
	return Runtime{BinaryPath: "/fake/codex", Version: "verified", Source: "external", AuthStrategy: "existing"}, nil
}
func (d *fakeDriver) Install(context.Context, Progress) (Runtime, error) {
	d.calls.Add(1)
	return Runtime{}, errors.New("unexpected install")
}
func (d *fakeDriver) Check(context.Context, Runtime) (Authentication, error) {
	if d.checkErr != nil {
		return Authentication{}, d.checkErr
	}
	if d.authState != "" {
		return Authentication{State: d.authState, CheckedAt: time.Now().UTC()}, nil
	}
	return Authentication{State: "authenticated", Scope: "existing", CheckedAt: time.Now().UTC()}, nil
}

func TestLoginRequiresNativeAuthenticationAndMissingInstallClearsReadiness(t *testing.T) {
	d := &fakeDriver{authState: "login_required"}
	m, _, _ := managerFixture(t, d)
	j, err := m.Start("codex", "login", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	j = waitJob(t, m, j.ID)
	if j.Status != "failed" || j.ErrorCode != "login_incomplete" {
		t.Fatalf("exit 0 claimed login: %+v", j)
	}
	d.authState = "authenticated"
	j, err = m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, j.ID)
	d.missing = true
	j, err = m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, m, j.ID)
	s, err := m.Snapshot("codex")
	if err != nil || s.Installation.State != "not_installed" || s.Readiness != "action_required" || s.NextAction != "prepare" {
		t.Fatalf("removed binary: %+v %v", s, err)
	}
}
func (d *fakeDriver) Login(ctx context.Context, r Runtime, update Progress) error {
	d.calls.Add(1)
	update("authorizing", &AuthorizationPrompt{URL: "https://auth.example.com/private-attempt", Code: "private-code"})
	if d.loginStarted != nil {
		close(d.loginStarted)
	}
	if d.wait {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func managerFixture(t *testing.T, d Driver) (*Manager, *Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "setup.db")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(Config{Scope: "binding-1", Drivers: map[string]Driver{"codex": d}, Online: func() bool { return true }}, s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); s.Close() })
	return m, s, path
}

func waitJob(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, err := m.Job(id)
		if err != nil {
			t.Fatal(err)
		}
		if j.Terminal() {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
	return Job{}
}

func TestSnapshotDoesNotProbeOrClaimLogin(t *testing.T) {
	d := &fakeDriver{}
	m, _, _ := managerFixture(t, d)
	s, err := m.Snapshot("codex")
	if err != nil {
		t.Fatal(err)
	}
	if s.Readiness != "unknown" || s.Authentication.State != "unknown" || d.calls.Load() != 0 {
		t.Fatalf("snapshot=%+v", s)
	}
	j, err := m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if got := waitJob(t, m, j.ID); got.Status != "succeeded" {
		t.Fatalf("job=%+v", got)
	}
	s, _ = m.Snapshot("codex")
	if s.Readiness != "ready" || s.Installation.Source != "external" {
		t.Fatalf("checked=%+v", s)
	}
}

func TestLoginIsIdempotentCancellableAndDoesNotPersistAuthorization(t *testing.T) {
	d := &fakeDriver{wait: true, loginStarted: make(chan struct{})}
	m, _, path := managerFixture(t, d)
	requestID := uuid.NewString()
	j, err := m.Start("codex", "login", requestID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.loginStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("login did not start")
	}
	again, err := m.Start("codex", "login", requestID)
	if err != nil || again.ID != j.ID || d.calls.Load() != 1 {
		t.Fatal("duplicate login process")
	}
	if _, err = m.Start("codex", "check", requestID); ErrorCode(err) != "request_conflict" {
		t.Fatalf("request conflict=%v", err)
	}
	if _, err = m.Start("codex", "login", uuid.NewString()); ErrorCode(err) != "operation_in_progress" {
		t.Fatalf("operation conflict=%v", err)
	}
	active, _ := m.Job(j.ID)
	if active.Authorization == nil || active.Authorization.Code != "private-code" {
		t.Fatal("missing local authorization prompt")
	}
	for _, file := range []string{path, path + "-wal"} {
		data, _ := os.ReadFile(file)
		if strings.Contains(string(data), "private-code") || strings.Contains(string(data), "private-attempt") {
			t.Fatal("authorization persisted")
		}
	}
	if _, err = m.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, m, j.ID)
	if done.Status != "cancelled" || done.Authorization != nil {
		t.Fatalf("cancel result=%+v", done)
	}
	if replay, err := m.Start("codex", "login", requestID); err != nil || replay.ID != j.ID {
		t.Fatal("terminal idempotency lost")
	}
}

func TestProbeFailureIsUnknownAndDoesNotLeakDriverError(t *testing.T) {
	m, _, path := managerFixture(t, &fakeDriver{checkErr: errors.New("secret-raw-cli-output")})
	j, err := m.Start("codex", "check", uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	j = waitJob(t, m, j.ID)
	s, _ := m.Snapshot("codex")
	if j.Status != "failed" || s.Authentication.State != "unknown" || s.Readiness == "ready" {
		t.Fatalf("job=%+v snapshot=%+v", j, s)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "secret-raw-cli-output") {
		t.Fatal("raw CLI error persisted")
	}
}

func TestStoreRestartRecoveryAndScopeIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup.db")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	j := Job{ID: uuid.NewString(), Provider: "codex", Action: "login", RequestID: uuid.NewString(), Status: "waiting_user", Phase: "authorizing", Revision: 2, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(time.Minute)}
	if err = s.CreateJob("binding-1", j); err != nil {
		t.Fatal(err)
	}
	if err = s.saveProfile("binding-1", "codex", profile{Runtime: Runtime{BinaryPath: "/previous/codex", Source: "external"}, Authentication: Authentication{State: "authenticated"}, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := New(Config{Scope: "binding-1", Drivers: map[string]Driver{"codex": &fakeDriver{}}}, s)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	snapshot, snapshotErr := m.Snapshot("codex")
	if snapshotErr != nil || snapshot.Authentication.State != "unknown" || snapshot.Readiness == "ready" {
		t.Fatalf("interrupted setup reused stale authentication: %+v %v", snapshot, snapshotErr)
	}
	restored, err := m.Job(j.ID)
	if err != nil || restored.Status != "interrupted" || restored.Revision <= j.Revision {
		t.Fatalf("restored=%+v err=%v", restored, err)
	}
	other, err := New(Config{Scope: "binding-2", Drivers: map[string]Driver{"codex": &fakeDriver{}}}, s)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = other.Job(j.ID); ErrorCode(err) != "job_not_found" {
		t.Fatalf("cross-scope read=%v", err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("database mode=%v", info.Mode())
	}
}
