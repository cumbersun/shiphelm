package logic

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type RecoverableAcceptanceRun struct {
	ID          string     `json:"id"`
	ScheduledAt time.Time  `json:"scheduledAt"`
	State       string     `json:"state"`
	LeaseUntil  *time.Time `json:"leaseUntil,omitempty"`
}

type RecoverableAcceptanceRuns struct {
	Items      []RecoverableAcceptanceRun `json:"items"`
	NextCursor string                     `json:"nextCursor,omitempty"`
}

type AcceptanceRunRecoveryOutcome struct {
	RunID   string `json:"runId"`
	State   string `json:"state"`
	Created int    `json:"created"`
	Failed  int    `json:"failed"`
}

func (s *MissionService) acceptanceRunRecoveryOperator() (string, error) {
	user, err := GetUserIDFromCtx(s.ctx)
	if err != nil || user == "" || !IsAdminFromCtx(s.ctx) {
		return "", productacceptance.ErrForbidden
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return "", fmt.Errorf("acceptance database not configured")
	}
	return user, nil
}

func (s *MissionService) RecoverableAcceptanceRuns(cursor string) (RecoverableAcceptanceRuns, error) {
	const pageSize = 25
	out := RecoverableAcceptanceRuns{Items: []RecoverableAcceptanceRun{}}
	if _, err := s.acceptanceRunRecoveryOperator(); err != nil {
		return out, err
	}
	store := productacceptance.NewStore(s.svcCtx.DefaultDB)
	environment := s.svcCtx.Config.AcceptanceTestBenchEnvironment()
	var after *productacceptance.Run
	if cursor != "" {
		run, err := store.RunInScope(s.ctx, cursor, environment, acceptancePolicyKey)
		if err != nil {
			return out, err
		}
		after = &run
	}
	runs, err := store.RecoverableRunPage(s.ctx, environment, acceptancePolicyKey, after, pageSize+1)
	if err != nil {
		return out, err
	}
	if len(runs) > pageSize {
		runs = runs[:pageSize]
		out.NextCursor = runs[pageSize-1].ID
	}
	for _, run := range runs {
		out.Items = append(out.Items, RecoverableAcceptanceRun{ID: run.ID, ScheduledAt: run.ScheduledAt, State: run.State, LeaseUntil: run.LeaseUntil})
	}
	return out, nil
}

func (s *MissionService) ResumeAcceptanceRun(id string) (AcceptanceRunRecoveryOutcome, error) {
	var out AcceptanceRunRecoveryOutcome
	operator, err := s.acceptanceRunRecoveryOperator()
	if err != nil {
		return out, err
	}
	store := productacceptance.NewStore(s.svcCtx.DefaultDB)
	environment := s.svcCtx.Config.AcceptanceTestBenchEnvironment()
	run, err := store.RunInScope(s.ctx, id, environment, acceptancePolicyKey)
	if err != nil {
		return out, err
	}
	out = AcceptanceRunRecoveryOutcome{RunID: run.ID, State: run.State}
	if run.State == "completed" {
		return out, nil
	}
	owner := "acceptance/manual/" + uuid.NewString()
	run, err = store.AcquireRunLease(s.ctx, run.ID, owner, acceptanceLeaseTTL)
	if errors.Is(err, productacceptance.ErrLeaseLost) {
		current, readErr := store.RunInScope(s.ctx, id, environment, acceptancePolicyKey)
		if readErr != nil {
			return out, readErr
		}
		if current.State == "completed" {
			out.State = current.State
			return out, nil
		}
	}
	if err != nil {
		return out, err
	}
	logger := logx.WithContext(s.ctx)
	logger.Infof("product acceptance manual recovery started: run_id=%s environment=%s operator_id=%s", run.ID, environment, operator)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.ReleaseRunLease(ctx, run, owner); err != nil {
			logger.Errorf("product acceptance manual recovery lease release failed: run_id=%s error=%v", run.ID, err)
		}
	}()
	progress, err := resumeAcceptanceRun(s.ctx, s.svcCtx, store, run, owner)
	logger.Infof("product acceptance manual recovery finished: run_id=%s environment=%s operator_id=%s state=%s created=%d failed=%d error=%v", run.ID, environment, operator, progress.State, progress.Created, progress.Failed, err)
	out.State, out.Created, out.Failed = progress.State, progress.Created, progress.Failed
	if err != nil && progress.State == "completed_with_errors" && progress.Failed > 0 && !errors.Is(err, productacceptance.ErrLeaseLost) && s.ctx.Err() == nil {
		// ResumeRun can report failures after persisting them. Verify the
		// final state before returning a partial-success response.
		latest, readErr := store.RunInScope(s.ctx, run.ID, environment, acceptancePolicyKey)
		if readErr == nil && latest.State == progress.State && latest.FencingToken == run.FencingToken {
			return out, nil
		}
	}
	return out, err
}

func resumeAcceptanceRun(ctx context.Context, s *svc.ServiceContext, store *productacceptance.Store, run productacceptance.Run, owner string) (productacceptance.RunProgress, error) {
	var progress productacceptance.RunProgress
	cfg := s.ConfPtr()
	err := runAcceptanceWithLease(ctx, 30*time.Second, func(workCtx context.Context) error {
		return store.RenewRunLease(workCtx, run.ID, owner, run.FencingToken, acceptanceLeaseTTL)
	}, func(workCtx context.Context) error {
		service := NewMissionService(workCtx, s)
		var err error
		progress, err = store.WithTaskCreated(service.notifyAcceptanceMissionCreated).ResumeRun(workCtx, productacceptance.ResumeRunInput{
			RunID: run.ID, Owner: owner, FencingToken: run.FencingToken, Now: time.Now,
			RequirementURL: func(f productacceptance.FrozenFacts) (string, error) {
				return larknotify.RequirementBoardURL(cfg, f.RequirementID), nil
			},
		}, service.acceptanceEventWriter)
		return err
	})
	return progress, err
}
