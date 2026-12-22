package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const acceptanceNacosChildKey = "PRODUCT_ACCEPTANCE_NACOS_CHILD_CONFIG"

type acceptanceNacosChildInput struct {
	Address, DSN, DataID, Group, Environment, Root, StatePath, HoldPath, ReleasePath string
	Origin, Started                                                                  time.Time
}
type acceptanceNacosChildState struct {
	PID         int
	Calls       int64
	Fingerprint string
}
type acceptanceNacosChild struct {
	input   acceptanceNacosChildInput
	command *exec.Cmd
	log     *os.File
	done    chan error
}
type acceptanceNacosProcessGroup struct {
	t        *testing.T
	base     acceptanceNacosChildInput
	children []*acceptanceNacosChild
}

func newAcceptanceNacosProcessGroup(t *testing.T, address, dsn, dataID, group, environment string) *acceptanceNacosProcessGroup {
	root := t.TempDir()
	return &acceptanceNacosProcessGroup{t: t, base: acceptanceNacosChildInput{Address: address, DSN: dsn, DataID: dataID, Group: group, Environment: environment, Root: root, HoldPath: filepath.Join(root, "creation-held"), ReleasePath: filepath.Join(root, "creation-released")}}
}
func (g *acceptanceNacosProcessGroup) read(child *acceptanceNacosChild) (acceptanceNacosChildState, bool) {
	body, err := os.ReadFile(child.input.StatePath)
	if os.IsNotExist(err) {
		return acceptanceNacosChildState{}, false
	}
	if err != nil {
		g.t.Fatal(err)
	}
	var state acceptanceNacosChildState
	if err := json.Unmarshal(body, &state); err != nil {
		g.t.Fatal(err)
	}
	return state, true
}
func (g *acceptanceNacosProcessGroup) ready() bool {
	if len(g.children) != 2 {
		return false
	}
	pids := map[int]bool{}
	for _, child := range g.children {
		state, ok := g.read(child)
		if !ok || state.Calls < 2 || state.PID != child.command.Process.Pid {
			return false
		}
		pids[state.PID] = true
	}
	if len(pids) == 2 {
		g.t.Logf("two independent ready coordinator PIDs: %d %d", g.children[0].command.Process.Pid, g.children[1].command.Process.Pid)
	}
	return len(pids) == 2
}
func (g *acceptanceNacosProcessGroup) matches(module config.ProductAcceptanceReviewConf) bool {
	expected, err := module.Fingerprint()
	if err != nil {
		g.t.Fatal(err)
	}
	if len(g.children) != 2 {
		return false
	}
	for _, child := range g.children {
		state, ok := g.read(child)
		if !ok || state.Fingerprint != expected || state.PID != child.command.Process.Pid {
			return false
		}
	}
	return true
}
func (g *acceptanceNacosProcessGroup) held() bool {
	_, err := os.Stat(g.base.HoldPath)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		g.t.Fatal(err)
	}
	return true
}
func (g *acceptanceNacosProcessGroup) release() {
	if err := os.WriteFile(g.base.ReleasePath, []byte("release"), 0600); err != nil {
		g.t.Error(err)
	}
}
func (g *acceptanceNacosProcessGroup) start(origin time.Time) func() {
	executable, err := os.Executable()
	if err != nil {
		g.t.Fatal(err)
	}
	children := make([]*acceptanceNacosChild, 0, 2)
	started := time.Now()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			for _, child := range children {
				_ = child.command.Process.Signal(os.Interrupt)
			}
			for _, child := range children {
				select {
				case err := <-child.done:
					if err != nil {
						body, _ := os.ReadFile(child.log.Name())
						g.t.Errorf("Nacos child %d failed: %v\n%s", child.command.Process.Pid, err, body)
					}
				case <-time.After(8 * time.Second):
					_ = child.command.Process.Kill()
					<-child.done
					g.t.Errorf("Nacos child %d did not exit", child.command.Process.Pid)
				}
				_ = child.log.Close()
			}
		})
	}
	g.t.Cleanup(stop)
	for i := 0; i < 2; i++ {
		input := g.base
		input.Root = filepath.Join(g.base.Root, uuid.NewString())
		if err := os.MkdirAll(input.Root, 0700); err != nil {
			g.t.Fatal(err)
		}
		input.StatePath = filepath.Join(input.Root, "state.json")
		input.Origin, input.Started = origin, started
		body, err := json.Marshal(input)
		if err != nil {
			g.t.Fatal(err)
		}
		command := exec.Command(executable, "-test.run=^TestAcceptanceNacosCoordinatorChild$", "-test.v")
		command.Env = append(os.Environ(), acceptanceNacosChildKey+"="+string(body))
		log, err := os.Create(filepath.Join(input.Root, "child.log"))
		if err != nil {
			g.t.Fatal(err)
		}
		command.Stdout, command.Stderr = log, log
		child := &acceptanceNacosChild{input: input, command: command, log: log, done: make(chan error, 1)}
		if err := command.Start(); err != nil {
			_ = log.Close()
			g.t.Fatal(err)
		}
		children = append(children, child)
		go func() { child.done <- command.Wait() }()
	}
	g.children = children
	return stop
}

// Only the parent test supplies this fixture envelope. Each child has its own
// Nacos SDK listener, reload loop and coordinator process.
func TestAcceptanceNacosCoordinatorChild(t *testing.T) {
	rawInput := os.Getenv(acceptanceNacosChildKey)
	if rawInput == "" {
		t.Skip("owned subprocess entry")
	}
	var input acceptanceNacosChildInput
	if err := json.Unmarshal([]byte(rawInput), &input); err != nil {
		t.Fatal(err)
	}
	host, rawPort, err := net.SplitHostPort(input.Address)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("owned Nacos required", err)
	}
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("invalid fixture port", err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: input.DSN, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_coordinator_nacos_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("dedicated coordinator fixture required", err)
	}
	source, startup, err := config.OpenNacosConfig(config.NacosConfig{IP: host, Port: port, Configs: map[string]config.NacosConfigItem{"default": {DataID: input.DataID, Group: input.Group, Format: "yaml", TimeoutMs: 5000, NotLoadCacheAtStart: true, LogDir: filepath.Join(input.Root, "log"), CacheDir: filepath.Join(input.Root, "cache"), LogLevel: "error"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	releaseCreation := make(chan struct{})
	heldOutbox := &acceptanceHeldCreationOutbox{ActivityOutboxRepository: repo.NewActivityOutboxRepository(db), ready: make(chan struct{}), release: releaseCreation}
	service := &svc.ServiceContext{DefaultDB: db, Config: *startup, ActivityOutboxRepo: heldOutbox}
	service.Config.Mode = input.Environment
	service.SetLiveConfig(startup)
	var calls atomic.Int64
	var reportMu sync.Mutex
	report := func() {
		reportMu.Lock()
		defer reportMu.Unlock()
		fingerprint, err := service.ConfPtr().ProductAcceptanceReview.Fingerprint()
		if err != nil {
			panic(err)
		}
		body, err := json.Marshal(acceptanceNacosChildState{PID: os.Getpid(), Calls: calls.Load(), Fingerprint: fingerprint})
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(input.StatePath+".next", body, 0600); err != nil {
			panic(err)
		}
		if err := os.Rename(input.StatePath+".next", input.StatePath); err != nil {
			panic(err)
		}
	}
	report()
	source.StartHotReload(func(next *config.Config) { service.SetLiveConfig(next); report() })
	go func() {
		select {
		case <-heldOutbox.ready:
			if err := os.WriteFile(input.HoldPath, []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
				panic(err)
			}
		case <-ctx.Done():
			return
		}
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := os.Stat(input.ReleasePath); err == nil {
					close(releaseCreation)
					return
				} else if !os.IsNotExist(err) {
					panic(err)
				}
			}
		}
	}()
	runProductAcceptanceWorkerWithClock(ctx, service, func() time.Time { calls.Add(1); report(); return input.Origin.Add(time.Since(input.Started)) })
}
