/**
 * @file apps/backend/internal/platformws/backend.go
 * @module backend/platform-ws
 * @description Platform WebSocket 的 PostgreSQL 设备代次、heartbeat 对账、定向 dispatch 与 Event ACK 后端。
 * @owner Snow-Web3-BE
 */
package platformws

import (
	"context"
	"encoding/json"
	"errors"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"time"

	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Dispatch struct {
	RequestID, RunID, ConversationID string
	Payload                          protocol.RunDispatchPayload
}

type Backend interface {
	Authenticate(context.Context, string) (gatewaydevice.Device, error)
	Hello(context.Context, gatewaydevice.Device, string, string, protocol.HelloPayload) ([]protocol.RunReconcile, error)
	Heartbeat(context.Context, string, string, string, protocol.HeartbeatPayload) error
	Capability(context.Context, string, protocol.CapabilityReportPayload) error
	Accepted(context.Context, string, string, string, protocol.RunAcceptedPayload) error
	Rejected(context.Context, string, string, string, protocol.RunRejectedPayload) error
	Events(context.Context, string, string, []protocol.RunEvent) (localconversation.EventBatchACK, error)
	ResolveSkill(context.Context, string, string, protocol.SkillResolvePayload) (protocol.SkillResolveResultPayload, error)
	ClaimDispatches(context.Context, string, int) ([]Dispatch, error)
}

type SQLBackend struct {
	projectionWake    chan struct{}
	projectCompleted  func(context.Context) error
	materialValidator func(context.Context, string, string, []string) error
	db                *gorm.DB
	devices           *gatewaydevice.Service
	runs              localconversation.Repository
	skills            func(context.Context, protocol.SkillResolvePayload) ([]byte, error)
	skillPackages     func(context.Context, protocol.SkillResolvePayload) (string, error)
}

func (b *SQLBackend) SetMaterialValidator(validate func(context.Context, string, string, []string) error) {
	b.materialValidator = validate
}

func (b *SQLBackend) SetSkillPackageResolver(resolver func(context.Context, protocol.SkillResolvePayload) (string, error)) {
	b.skillPackages = resolver
}

func (b *SQLBackend) SetSkillResolver(resolver func(context.Context, protocol.SkillResolvePayload) ([]byte, error)) {
	if b != nil {
		b.skills = resolver
	}
}

func NewSQLBackend(db *gorm.DB, devices *gatewaydevice.Service, runs localconversation.Repository) *SQLBackend {
	if db == nil || devices == nil || runs == nil {
		return nil
	}
	return &SQLBackend{db: db, devices: devices, runs: runs, projectionWake: make(chan struct{}, 1), projectCompleted: func(ctx context.Context) error { return we.ProjectCompletedRuns(ctx, db) }}
}

func (b *SQLBackend) projectWorkflowResults(ctx context.Context) error {
	if err := b.projectCompleted(ctx); err != nil {
		return err
	}

	return nil
}

func (b *SQLBackend) StartOfflineSweeper(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-b.projectionWake:
				_ = b.projectWorkflowResults(ctx)
			case <-ticker.C:
				_ = b.projectWorkflowResults(ctx)
				cutoff := time.Now().UTC().Add(-60 * time.Second)
				now := time.Now().UTC()
				_ = b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs r SET status='running_unconfirmed',unconfirmed_at=?,updated_at=?,state_version=state_version+1 FROM local_gateway_devices g WHERE r.gateway_id=g.id AND r.status='running' AND (g.last_seen_at IS NULL OR g.last_seen_at<?)`, now, now, cutoff).Error
				dispatchCutoff := now.Add(-120 * time.Second)
				_ = b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs r SET status='failed',status_reason_code='dispatch_timeout',finished_at=?,updated_at=?,state_version=state_version+1 FROM local_gateway_devices g WHERE r.gateway_id=g.id AND r.status='dispatched' AND r.accepted_at IS NULL AND r.dispatched_at<? AND (g.last_seen_at IS NULL OR g.last_seen_at<?)`, now, now, dispatchCutoff, cutoff).Error
			}
		}
	}()
}

func (b *SQLBackend) Authenticate(ctx context.Context, token string) (gatewaydevice.Device, error) {
	return b.devices.Authenticate(ctx, token)
}

func (b *SQLBackend) Hello(ctx context.Context, device gatewaydevice.Device, bootID, connectionID string, hello protocol.HelloPayload) ([]protocol.RunReconcile, error) {
	capabilities, _ := json.Marshal(hello.Capabilities)
	now := time.Now().UTC()
	res := b.db.WithContext(ctx).Exec(`UPDATE local_gateway_devices SET gateway_version=?,protocol_version=1,capabilities=?::jsonb,last_boot_id=?,last_connection_id=?,last_seen_at=?,updated_at=? WHERE id=? AND revoked_at IS NULL`, hello.GatewayVersion, string(capabilities), bootID, connectionID, now, now, device.ID)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != 1 {
		return nil, errors.New("gateway device revoked")
	}
	for _, orphan := range hello.OrphanedRuns {
		if orphan.ExecutionBootID == "" {
			continue
		}
		if err := b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs SET status='interrupted',status_reason_code=?,finished_at=?,updated_at=?,state_version=state_version+1 WHERE id=? AND gateway_id=? AND status IN ('dispatched','running','running_unconfirmed','stopping') AND (accepted_boot_id IS NULL OR accepted_boot_id=?)`, orphan.Reason, now, now, orphan.RunID, device.ID, orphan.ExecutionBootID).Error; err != nil {
			return nil, err
		}
	}
	for _, active := range hello.ActiveRuns {
		if active.ExecutionBootID == "" {
			continue
		}
		if err := b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs
			SET status=CASE WHEN status='running_unconfirmed' AND started_at IS NOT NULL THEN 'running' ELSE status END,
				accepted_at=COALESCE(accepted_at,?),accepted_boot_id=COALESCE(accepted_boot_id,?),
				unconfirmed_at=NULL,updated_at=?,state_version=state_version+1
			WHERE id=? AND gateway_id=? AND status IN ('dispatched','running','running_unconfirmed','stopping')
				AND (accepted_boot_id IS NULL OR accepted_boot_id=?)
 AND (status='running_unconfirmed' OR accepted_at IS NULL OR accepted_boot_id IS NULL)`, now, active.ExecutionBootID, now, active.RunID, device.ID, active.ExecutionBootID).Error; err != nil {
			return nil, err
		}
	}
	runIDs := make([]string, 0, len(hello.ActiveRuns)+len(hello.Outbox)+len(hello.OrphanedRuns))
	for _, orphan := range hello.OrphanedRuns {
		runIDs = append(runIDs, orphan.RunID)
	}
	for _, active := range hello.ActiveRuns {
		runIDs = append(runIDs, active.RunID)
	}
	for _, outbox := range hello.Outbox {
		runIDs = append(runIDs, outbox.RunID)
	}
	if len(runIDs) == 0 {
		return []protocol.RunReconcile{}, nil
	}
	var rows []struct {
		ID                  string
		PersistedThroughSeq int64
		Status              string
	}
	if err := b.db.WithContext(ctx).Raw(`SELECT id,persisted_through_seq,status FROM local_conversation_runs WHERE gateway_id=? AND id IN ?`, device.ID, runIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]protocol.RunReconcile, 0, len(rows))
	for _, row := range rows {
		result = append(result, protocol.RunReconcile{RunID: row.ID, PersistedThroughSeq: row.PersistedThroughSeq, PlatformStatus: row.Status})
	}
	return result, nil
}

func (b *SQLBackend) Heartbeat(ctx context.Context, gatewayID, bootID, connectionID string, heartbeat protocol.HeartbeatPayload) error {
	now := time.Now().UTC()
	return b.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Exec(`UPDATE local_gateway_devices SET last_seen_at=?,updated_at=? WHERE id=? AND last_boot_id=? AND last_connection_id=? AND revoked_at IS NULL`, now, now, gatewayID, bootID, connectionID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("stale gateway connection")
		}
		if len(heartbeat.AcceptedRunIDs) == 0 {
			return nil
		}
		return tx.Model(&localconversation.Run{}).
			Where("gateway_id=? AND status='dispatched' AND accepted_at IS NULL AND id IN ?", gatewayID, heartbeat.AcceptedRunIDs).
			Updates(map[string]any{
				"accepted_at":      gorm.Expr("COALESCE(accepted_at, ?)", now),
				"accepted_boot_id": gorm.Expr("COALESCE(accepted_boot_id, ?)", bootID),
				"state_version":    gorm.Expr("state_version+1"),
				"updated_at":       now,
			}).Error
	})
}

func (b *SQLBackend) Capability(ctx context.Context, gatewayID string, capability protocol.CapabilityReportPayload) error {
	data, err := json.Marshal(capability.Providers)
	if err != nil {
		return err
	}
	return b.db.WithContext(ctx).Exec(`UPDATE local_gateway_devices SET provider_capabilities=?::jsonb,updated_at=? WHERE id=? AND revoked_at IS NULL`, string(data), time.Now().UTC(), gatewayID).Error
}

func (b *SQLBackend) Accepted(ctx context.Context, gatewayID, runID, bootID string, accepted protocol.RunAcceptedPayload) error {
	result := b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs SET status_reason_code=NULL,status_reason_message=NULL,next_dispatch_at=NULL,accepted_at=?,accepted_boot_id=?,updated_at=?,state_version=state_version+1 WHERE id=? AND gateway_id=? AND status='dispatched' AND dispatch_version=?`, accepted.AcceptedAt.Time, bootID, time.Now().UTC(), runID, gatewayID, accepted.DispatchVersion)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return localconversation.ErrStateVersionConflict
	}
	return nil
}

func (b *SQLBackend) Rejected(ctx context.Context, gatewayID, runID, requestID string, rejected protocol.RunRejectedPayload) error {
	if requestID == "" {
		return errors.New("rejection requires dispatch request id")
	}
	now := time.Now().UTC()
	if rejected.Retryable && (rejected.Code == protocol.ErrNoCapacity || rejected.Code == protocol.ErrProviderSetupBusy) {
		message := "本机执行容量暂满，等待自动重试"
		if rejected.Code == protocol.ErrProviderSetupBusy {
			message = "当前工具正在准备，等待自动重试"
		}
		return b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs SET
   status_reason_code=?,status_reason_message=?,
   dispatch_retry_count=dispatch_retry_count+1,
   next_dispatch_at=?::timestamptz + (LEAST(60,5*power(2,LEAST(dispatch_retry_count,4))) * (0.8+random()*0.2)) * interval '1 second',
   updated_at=?,state_version=state_version+1
   WHERE id=? AND gateway_id=? AND status='dispatched' AND accepted_at IS NULL AND dispatch_request_id=?`, rejected.Code, message, now, now, runID, gatewayID, requestID).Error
	}
	return b.db.WithContext(ctx).Exec(`UPDATE local_conversation_runs SET status='failed',status_reason_code=?,status_reason_message=?,finished_at=?,updated_at=?,state_version=state_version+1 WHERE id=? AND gateway_id=? AND status='dispatched' AND accepted_at IS NULL AND dispatch_request_id=?`, rejected.Code, rejected.Message, now, now, runID, gatewayID, requestID).Error
}

func (b *SQLBackend) Events(ctx context.Context, gatewayID, runID string, events []protocol.RunEvent) (localconversation.EventBatchACK, error) {
	ack, err := b.runs.PersistEventBatch(ctx, gatewayID, runID, events)
	if err == nil && ack.Status == localconversation.RunCompleted {
		// Persistence has committed. Wake the single projection worker without
		// blocking ACK or launching a goroutine per event; periodic scans retry.
		select {
		case b.projectionWake <- struct{}{}:
		default:
		}
	}
	return ack, err
}

func (b *SQLBackend) ResolveSkill(ctx context.Context, gatewayID, runID string, request protocol.SkillResolvePayload) (protocol.SkillResolveResultPayload, error) {
	if (request.PackageObjectID == "" && b.skills == nil) || (request.PackageObjectID != "" && b.skillPackages == nil) || request.SkillID == "" || request.Version == "" || request.Digest == "" {
		return protocol.SkillResolveResultPayload{}, errors.New("skill resolver unavailable")
	}
	reference := protocol.SkillRef{SkillID: request.SkillID, Version: request.Version, Digest: request.Digest, Source: "platform", PackageObjectID: request.PackageObjectID}
	if request.PackageObjectID != "" {
		if err := reference.ValidatePackage(); err != nil {
			return protocol.SkillResolveResultPayload{}, err
		}
	}
	ref, _ := json.Marshal([]protocol.SkillRef{reference})
	var allowed int64
	if err := b.db.WithContext(ctx).Raw(`SELECT count(*) FROM local_conversation_runs WHERE id=? AND gateway_id=? AND skill_refs @> ?::jsonb`, runID, gatewayID, string(ref)).Scan(&allowed).Error; err != nil {
		return protocol.SkillResolveResultPayload{}, err
	}
	if allowed != 1 {
		return protocol.SkillResolveResultPayload{}, errors.New("skill is not referenced by run")
	}
	if request.PackageObjectID != "" {
		url, err := b.skillPackages(ctx, request)
		return protocol.SkillResolveResultPayload{SkillID: request.SkillID, Version: request.Version, Digest: request.Digest, PackageObjectID: request.PackageObjectID, DownloadURL: url}, err
	}
	content, err := b.skills(ctx, request)
	if err != nil {
		return protocol.SkillResolveResultPayload{}, err
	}
	return protocol.SkillResolveResultPayload{SkillID: request.SkillID, Version: request.Version, Digest: request.Digest, Content: content}, nil
}

func (b *SQLBackend) ClaimDispatches(ctx context.Context, gatewayID string, limit int) ([]Dispatch, error) {
	if limit <= 0 {
		return []Dispatch{}, nil
	}
	if limit > 20 {
		limit = 20
	}
	var dispatches []Dispatch
	err := b.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var unaccepted []localconversation.Run
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("gateway_id = ? AND status = 'dispatched' AND accepted_at IS NULL AND dispatch_request_id IS NOT NULL AND (next_dispatch_at IS NULL OR next_dispatch_at<=?)", gatewayID, time.Now().UTC()).
			Order("dispatched_at ASC, id ASC").Limit(limit).Find(&unaccepted).Error; err != nil {
			return err
		}
		for _, run := range unaccepted {
			if err := localconversation.CheckPermissionGateway(tx, gatewayID, run.AgentSnapshot, run.Provider); err != nil {
				if updateErr := tx.Model(&localconversation.Run{}).Where("id=?", run.ID).Updates(map[string]any{"status": "failed", "status_reason_code": "permission_gateway_upgrade", "status_reason_message": err.Error(), "finished_at": time.Now().UTC(), "state_version": gorm.Expr("state_version+1")}).Error; updateErr != nil {
					return updateErr
				}
				continue
			}
			if err := tx.Model(&localconversation.Run{}).Where("id=?", run.ID).Update("next_dispatch_at", time.Now().UTC().Add(15*time.Second)).Error; err != nil {
				return err
			}
			dispatches = append(dispatches, dispatchForRun(run, *run.DispatchRequestID))
		}
		remaining := limit - len(dispatches)
		if remaining <= 0 {
			return nil
		}
		var runs []localconversation.Run
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where(`gateway_id = ? AND status = 'queued'
                AND EXISTS (SELECT 1 FROM local_conversations c WHERE c.id=local_conversation_runs.conversation_id AND c.queue_paused=false AND (c.status='active' OR (c.status='archived' AND c.workflow_step_id IS NOT NULL)))
				AND id = (SELECT first_queued.id FROM local_conversation_runs first_queued
					WHERE first_queued.conversation_id=local_conversation_runs.conversation_id
						AND first_queued.gateway_id=? AND first_queued.status='queued'
					ORDER BY first_queued.created_at ASC, first_queued.id ASC LIMIT 1)
				AND NOT EXISTS (SELECT 1 FROM local_conversation_runs active
					WHERE active.conversation_id=local_conversation_runs.conversation_id
						AND active.status IN ('dispatched','running','running_unconfirmed','stopping'))`, gatewayID, gatewayID).
			Order("created_at ASC, id ASC").Limit(remaining).Find(&runs).Error
		if err != nil {
			return err
		}
		for _, run := range runs {
			// Serialize pause/resume with dispatch, then re-read after acquiring the lock.
			var conversation localconversation.Conversation
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", run.ConversationID).Take(&conversation).Error; err != nil {
				return err
			}
			if !localconversation.CanDispatchConversation(conversation) {
				continue
			}
			var message localconversation.Message
			if err := tx.Where("id=?", run.UserMessageID).Take(&message).Error; err != nil {
				return err
			}
			var meta struct {
				Materials []localconversation.Material `json:"materials"`
			}
			if err := json.Unmarshal(message.ContentMeta, &meta); err != nil {
				return err
			}
			if len(meta.Materials) > 0 {
				ids := []string{}
				for _, item := range meta.Materials {
					ids = append(ids, item.ID)
				}
				if b.materialValidator == nil || b.materialValidator(ctx, run.UserID, run.ConversationID, ids) != nil {
					if err := tx.Model(&localconversation.Run{}).Where("id=?", run.ID).Updates(map[string]any{"status": "failed", "status_reason_code": "material_access_revoked", "status_reason_message": "任务资料已失效或无权访问，请重新选择后发送", "finished_at": time.Now().UTC(), "state_version": gorm.Expr("state_version+1")}).Error; err != nil {
						return err
					}
					continue
				}
			}
			if err := localconversation.CheckPermissionGateway(tx, gatewayID, run.AgentSnapshot, run.Provider); err != nil {
				if err := tx.Model(&localconversation.Run{}).Where("id=?", run.ID).Updates(map[string]any{"status": "failed", "status_reason_code": "permission_gateway_upgrade", "status_reason_message": err.Error(), "finished_at": time.Now().UTC(), "state_version": gorm.Expr("state_version+1")}).Error; err != nil {
					return err
				}
				continue
			}
			// Use the last completed provider session, not the session at enqueue time.
			run.ProviderSessionIDBefore = conversation.CurrentProviderSessionID
			if err := tx.Model(&localconversation.Run{}).Where("id=?", run.ID).Update("provider_session_id_before", run.ProviderSessionIDBefore).Error; err != nil {
				return err
			}
			requestID := uuid.NewString()
			result := tx.Model(&localconversation.Run{}).Where("id=? AND status='queued' AND state_version=?", run.ID, run.StateVersion).Updates(map[string]any{"next_dispatch_at": time.Now().UTC().Add(15 * time.Second), "status": localconversation.RunDispatched, "dispatch_request_id": requestID, "dispatched_at": time.Now().UTC(), "updated_at": time.Now().UTC(), "state_version": gorm.Expr("state_version+1")})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				continue
			}
			run.DispatchVersion = 1
			run.DispatchRequestID = &requestID
			dispatches = append(dispatches, dispatchForRun(run, requestID))
		}
		return nil
	})
	return dispatches, err
}

func dispatchForRun(run localconversation.Run, requestID string) Dispatch {
	version := run.DispatchVersion
	if version <= 0 {
		version = 1
	}
	payload := protocol.RunDispatchPayload{WorkflowArtifacts: run.WorkflowInputRevision != nil, DispatchVersion: version, UserID: run.UserID, Provider: run.Provider, Model: run.Model, ProviderSessionID: run.ProviderSessionIDBefore, Prompt: run.PromptSnapshot, AgentSnapshot: run.AgentSnapshot, CreatedAt: protocol.RFC3339Time{Time: run.CreatedAt.UTC()}}
	var config struct {
		Mode string `json:"execution_permission_mode"`
	}
	_ = json.Unmarshal(run.AgentSnapshot, &config)
	payload.PermissionMode = config.Mode
	if run.WorkspaceRef != nil {
		payload.WorkspaceRef = *run.WorkspaceRef
	}
	_ = json.Unmarshal(run.SkillRefs, &payload.SkillRefs)
	_ = json.Unmarshal(run.LocalSkillRefs, &payload.LocalSkillRefs)
	_ = json.Unmarshal(run.FileRefs, &payload.FileRefs)
	return Dispatch{RequestID: requestID, RunID: run.ID, ConversationID: run.ConversationID, Payload: payload}
}
