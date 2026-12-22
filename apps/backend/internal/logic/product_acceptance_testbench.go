package logic

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/acceptanceschedule"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"regexp"
	"time"
)

type AcceptanceTestBenchAction struct {
	Action   string `json:"action"`
	RunID    string `json:"runId"`
	Scenario string `json:"scenario"`
	RunDate  string `json:"runDate"`
}
type AcceptanceTestBenchOutcome struct {
	RunID   string `json:"runId,omitempty"`
	State   string `json:"state"`
	Created int    `json:"created"`
	Failed  int    `json:"failed"`
	Cleared int    `json:"cleared,omitempty"`
}
type AcceptanceTestBenchSettings struct {
	NextScheduledDate string `json:"nextScheduledDate,omitempty"`
	InitialWeekStart  string `json:"initialWeekStart"`
	Schedule          string `json:"schedule"`
	Ready             bool   `json:"ready"`
	Problem           string `json:"problem,omitempty"`
	CanDelete         bool   `json:"canDelete"`
	AutomaticEnabled  bool   `json:"automaticEnabled"`
}

func (s *MissionService) RequireAcceptanceTestBench() error {
	if !s.svcCtx.ConfPtr().ProductAcceptanceReview.TestBenchEnabled {
		return productacceptance.ErrForbidden
	}
	user, err := GetUserIDFromCtx(s.ctx)
	if err != nil || user == "" {
		return productacceptance.ErrForbidden
	}
	return nil
}

// When enabled, the test bench is available to authenticated users. Keep this actor local
// to the console; formal management operations retain their own authorization.
func (s *MissionService) acceptanceTestBenchActor() (productacceptance.ManagementActor, error) {
	if err := s.RequireAcceptanceTestBench(); err != nil {
		return productacceptance.ManagementActor{}, err
	}
	if s.svcCtx.DefaultDB == nil {
		return productacceptance.ManagementActor{}, fmt.Errorf("acceptance database not configured")
	}
	user, _ := GetUserIDFromCtx(s.ctx)
	return productacceptance.ManagementActor{UserID: user, CanManage: true}, nil
}
func (s *MissionService) AcceptanceTestBenchSettings() (AcceptanceTestBenchSettings, error) {
	if err := s.RequireAcceptanceTestBench(); err != nil {
		return AcceptanceTestBenchSettings{}, err
	}
	conf := s.svcCtx.ConfPtr()
	module, _, _, err := acceptanceWorkerConfiguration(conf)
	out := AcceptanceTestBenchSettings{InitialWeekStart: module.InitialWeekStart, Schedule: module.Schedule, Ready: err == nil, AutomaticEnabled: module.Enabled, CanDelete: s.svcCtx.Config.AcceptanceTestBenchEnvironment() == "test"}
	if err != nil {
		out.Problem = err.Error()
	}
	if err == nil {
		next, nextErr := productacceptance.NextScheduledInScope(time.Now(), module.Schedule, module.InitialWeekStart)
		if nextErr != nil {
			return out, nextErr
		}
		zone, zoneErr := time.LoadLocation("Asia/Shanghai")
		if zoneErr != nil {
			return out, zoneErr
		}
		out.NextScheduledDate = next.In(zone).Format("2006-01-02")
	}
	return out, nil
}
func (s *MissionService) AcceptanceTestBenchPage(kind, runID, cursor, state string) (productacceptance.TestBenchPage, error) {
	if err := s.RequireAcceptanceTestBench(); err != nil {
		return productacceptance.TestBenchPage{}, err
	}
	actor, err := s.acceptanceTestBenchActor()
	if err != nil {
		return productacceptance.TestBenchPage{}, err
	}
	return productacceptance.NewStore(s.svcCtx.DefaultDB).TestBenchPage(s.ctx, actor, s.svcCtx.Config.AcceptanceTestBenchEnvironment(), kind, runID, cursor, state)
}

var testBenchScenario = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

func testBenchScheduledAt(date, schedule string) (time.Time, error) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Time{}, err
	}
	weekly, err := acceptanceschedule.Parse(schedule)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %v", productacceptance.ErrInvalidInput, err)
	}
	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil || day.Weekday() != weekly.Weekday || day.Format("2006-01-02") != date {
		return time.Time{}, fmt.Errorf("%w: 请选择上海时间的周%s日期，与调度规则一致", productacceptance.ErrInvalidInput, []string{"日", "一", "二", "三", "四", "五", "六"}[weekly.Weekday])
	}
	return time.Date(day.Year(), day.Month(), day.Day(), weekly.Hour, weekly.Minute, 0, 0, loc), nil
}
func (s *MissionService) AcceptanceTestBenchAction(input AcceptanceTestBenchAction) (AcceptanceTestBenchOutcome, error) {
	out := AcceptanceTestBenchOutcome{}
	if err := s.RequireAcceptanceTestBench(); err != nil {
		return out, err
	}
	actor, err := s.acceptanceTestBenchActor()
	if err != nil {
		return out, err
	}
	switch input.Action {
	case "refresh", "establish", "sample", "generate", "resume", "clear":
	default:
		return out, productacceptance.ErrInvalidInput
	}
	conf := s.svcCtx.ConfPtr()
	environment := s.svcCtx.Config.AcceptanceTestBenchEnvironment()
	store := productacceptance.NewStore(s.svcCtx.DefaultDB).WithTaskCreated(s.notifyAcceptanceMissionCreated)
	if input.Action == "clear" {
		if environment != "test" {
			return out, productacceptance.ErrForbidden
		}
		if input.RunID != "" || input.Scenario != "" || input.RunDate != "" {
			return out, productacceptance.ErrInvalidInput
		}
		count, err := store.ClearTestBenchRuns(s.ctx, actor, environment)
		return AcceptanceTestBenchOutcome{State: "cleared", Cleared: count}, err
	}
	owner := "testbench/" + uuid.NewString()
	var run productacceptance.Run
	if input.Action == "refresh" || input.Action == "establish" {
		module, _, fingerprint, configErr := acceptanceWorkerConfiguration(conf)
		if configErr != nil {
			return out, fmt.Errorf("%w: %v", productacceptance.ErrInvalidInput, configErr)
		}
		source := acceptanceSourceOptions(conf, module)
		if input.Action == "refresh" {
			// Compatibility action: readiness only; qualification belongs to
			// the same FreezeRun entry used by the Friday scheduler.
			out.State = "refreshed"
			return out, nil
		}
		if !testBenchScenario.MatchString(input.Scenario) {
			return out, fmt.Errorf("%w: 场景名仅支持 1–32 位字母、数字、下划线或连字符", productacceptance.ErrInvalidInput)
		}
		at, e := testBenchScheduledAt(input.RunDate, module.Schedule)
		if e != nil {
			return out, e
		}
		raw, e := acceptanceBatchConfig(module, source, actor.UserID)
		if e != nil {
			return out, e
		}
		var seed [8]byte
		if _, err = cryptorand.Read(seed[:]); err != nil {
			return out, err
		}
		var created bool
		run, created, err = store.EstablishPreparedRun(s.ctx, productacceptance.EstablishRunInput{Environment: environment, PolicyKey: productacceptance.TestBenchPolicyPrefix + input.Scenario, InitialWeekStart: module.InitialWeekStart, ScheduledAt: at, ConfigSnapshot: raw, Seed: int64(binary.LittleEndian.Uint64(seed[:]))}, owner, acceptanceLeaseTTL, func() error {
			if err := s.RequireAcceptanceTestBench(); err != nil {
				return err
			}
			_, _, fresh, err := acceptanceWorkerConfiguration(s.svcCtx.ConfPtr())
			if err != nil {
				return err
			}
			if fresh != fingerprint {
				return fmt.Errorf("%w: 配置已更新，请刷新后重试", productacceptance.ErrInvalidState)
			}
			return nil
		})
		if err != nil {
			return out, err
		}
		if created {
			s.releaseTestBenchLease(store, run, owner)
		}
		return AcceptanceTestBenchOutcome{RunID: run.ID, State: run.State}, nil
	}
	run, err = store.TestBenchRun(s.ctx, input.RunID, environment)
	if err != nil {
		return out, err
	}
	out.RunID = run.ID
	out.State = run.State
	if run.State == "completed" {
		return out, nil
	}
	if input.Action == "generate" && run.State == "snapshotting" {
		return out, productacceptance.ErrInvalidState
	}
	run, err = store.AcquireRunLease(s.ctx, run.ID, owner, acceptanceLeaseTTL)
	if err != nil {
		return out, err
	}
	defer s.releaseTestBenchLease(store, run, owner)
	err = runAcceptanceWithLease(s.ctx, 30*time.Second, func(ctx context.Context) error {
		return store.RenewRunLease(ctx, run.ID, owner, run.FencingToken, acceptanceLeaseTTL)
	}, func(ctx context.Context) error {
		if input.Action == "sample" {
			return store.SampleRun(ctx, run.ID, owner, run.FencingToken)
		}
		service := NewMissionService(ctx, s.svcCtx)
		progress, resumeErr := store.ResumeRun(ctx, productacceptance.ResumeRunInput{RunID: run.ID, Owner: owner, FencingToken: run.FencingToken, Now: time.Now, RequirementURL: func(f productacceptance.FrozenFacts) (string, error) {
			return larknotify.RequirementBoardURL(conf, f.RequirementID), nil
		}}, service.acceptanceEventWriter)
		out.State = progress.State
		out.Created = progress.Created
		out.Failed = progress.Failed
		// Selection failures remain persisted and visible; recovery uses this batch.
		if progress.State == "completed_with_errors" && progress.Failed > 0 && !errors.Is(resumeErr, productacceptance.ErrLeaseLost) && ctx.Err() == nil {
			persisted, readErr := store.TestBenchRun(ctx, run.ID, environment)
			if readErr == nil && persisted.State == "completed_with_errors" {
				return nil
			}
		}
		return resumeErr
	})
	if err == nil {
		latest, e := store.TestBenchRun(s.ctx, run.ID, environment)
		if e != nil {
			return out, e
		}
		out.State = latest.State
	}
	return out, err
}
func (s *MissionService) releaseTestBenchLease(store *productacceptance.Store, run productacceptance.Run, owner string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.ReleaseTestBenchLease(ctx, run, owner); err != nil {
		logx.WithContext(ctx).Errorf("testbench lease release failed: %v", err)
	}
}
