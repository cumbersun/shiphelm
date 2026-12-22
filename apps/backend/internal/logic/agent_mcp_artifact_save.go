package logic

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm/clause"
)

type agentArtifactSaveFields struct {
	Title        *string `json:"title,omitempty"`
	ArtifactInfo *string `json:"artifact_info,omitempty"`
	Format       string  `json:"format,omitempty"`
	SourceURL    string  `json:"source_url,omitempty"`
	ArtifactType *string `json:"artifact_type,omitempty"`
}
type agentArtifactSaveArguments struct {
	Target          types.AgentArtifactTarget `json:"target"`
	ArtifactID      string                    `json:"artifact_id,omitempty"`
	ExpectedVersion string                    `json:"expected_version,omitempty"`
	Patch           *agentArtifactSaveFields  `json:"patch,omitempty"`
	agentArtifactSaveFields
}

func validateAgentArtifactFields(f agentArtifactSaveFields, operation string) error {
	bad := func(s string) error { return fmt.Errorf("%w: %s", ErrAgentValidation, s) }
	if f.Title != nil && (*f.Title == "" || len(*f.Title) > 512) {
		return bad("title must contain 1..512 bytes")
	}
	if f.ArtifactInfo != nil && len(*f.ArtifactInfo) > int(agentArtifactInlineMaxBytes) {
		return ErrAgentResponseTooLarge
	}
	if f.Format != "" && (f.ArtifactInfo == nil || !isTextLikeFormat(f.Format)) {
		return bad("format requires text content and must be markdown/html/text")
	}
	if f.ArtifactType != nil && *f.ArtifactType != "FINAL" && *f.ArtifactType != "WORK_ITEM_INPUT" {
		return bad("artifact_type must be FINAL or WORK_ITEM_INPUT")
	}
	switch operation {
	case "create_text":
		if f.ArtifactInfo == nil || f.SourceURL != "" {
			return bad("text creation requires artifact_info only")
		}
	case "create_link":
		if f.SourceURL == "" || f.ArtifactInfo != nil || f.Format != "" {
			return bad("link creation requires source_url only")
		}
	case "update":
		if f.SourceURL != "" || f.ArtifactType != nil || (f.Title == nil && f.ArtifactInfo == nil) {
			return bad("edit requires title or content; finalize is a separate save operation")
		}
	case "finalize":
		if f.ArtifactType == nil || *f.ArtifactType != "FINAL" || f.ArtifactInfo != nil || f.SourceURL != "" || f.Title != nil {
			return bad("finalize accepts only artifact_type=FINAL")
		}
	default:
		return bad("unsupported operation")
	}
	return nil
}
func (l *AgentMCPLogic) ensureArtifactTargetOwnership(binding agentArtifactUploadBinding, record repo.ArtifactRecord) error {
	if binding.TargetType == "work_item" {
		if record.WorkItemID != binding.WorkItemID || record.RequirementNodeID != binding.RequirementNodeID {
			return ErrAgentArtifactNotFound
		}
		return nil
	}
	if binding.TargetType == "mission" {
		return NewMissionArtifactService(l.ctx, l.svcCtx).ensureMissionArtifactAccessible(record, binding.TargetID)
	}
	return ErrAgentArtifactNotFound
}
func (l *AgentMCPLogic) WriteArtifactSave(target types.AgentArtifactTarget, ref, operation string, request *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if err := validateAgentWriteRequest(request, "codrive.artifact.save"); err != nil {
		return nil, err
	}
	var args agentArtifactSaveArguments
	if err := decodeAgentArguments(request.Arguments, &args); err != nil {
		return nil, err
	}
	binding, err := l.resolveTypedArtifactTarget(target)
	if err != nil {
		return nil, err
	}
	inputOwner, err := l.resolveTypedArtifactTarget(args.Target)
	if err != nil {
		return nil, err
	}
	if inputOwner.TargetType != binding.TargetType || inputOwner.TargetID != binding.TargetID {
		return nil, ErrAgentArtifactNotFound
	}
	fields := args.agentArtifactSaveFields
	id := ""
	if ref != "" {
		id, err = l.resolveAgentArtifactRef(ref)
		if err != nil {
			return nil, err
		}
		argumentID, e := l.resolveAgentArtifactRef(args.ArtifactID)
		if e != nil {
			return nil, e
		}
		if argumentID != id || args.Patch == nil || args.ExpectedVersion == "" {
			return nil, ErrAgentValidation
		}
		fields = *args.Patch
	} else if args.ArtifactID != "" || args.Patch != nil || args.ExpectedVersion != "" {
		return nil, ErrAgentValidation
	}
	if err := validateAgentArtifactFields(fields, operation); err != nil {
		return nil, err
	}
	if binding.TargetType == "project" || binding.TargetType == "bug" && (id != "" || operation != "create_link") {
		return nil, fmt.Errorf("%w: target supports %v", ErrAgentBusinessRule, agentArtifactTargetOperations(binding.TargetType))
	}
	if binding.TargetType == "work_item" && operation == "finalize" && l.svcCtx.ConfPtr().NexusMaterialUploadEnabled() && !NewTaskArtifactLogic(l.ctx, l.svcCtx).nexusArtifactWebhookDeliveryEnabled() {
		return nil, fmt.Errorf("%w: document synchronization is not ready for confirmed Agent finalization", ErrAgentBusinessRule)
	}
	// Visibility/ownership must also be checked before the idempotency replay branch.
	if id != "" {
		if l.svcCtx.TaskArtifactRepo == nil {
			return nil, ErrAgentArtifactNotFound
		}
		if l.svcCtx.DefaultDB == nil {
			return nil, ErrAgentArtifactStorageUnavailable
		}
		var active int64
		if e := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("task_artifacts").Where("id=? AND deleted_at IS NULL AND status='ACTIVE'", id).Count(&active).Error; e != nil {
			return nil, e
		}
		if active == 0 {
			return nil, ErrAgentArtifactNotFound
		}
		current, e := l.svcCtx.TaskArtifactRepo.Find(l.ctx, id)
		if e != nil {
			return nil, e
		}
		if e := l.ensureArtifactTargetOwnership(binding, current); e != nil {
			return nil, e
		}
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	actionType := "AGENT_" + strings.ToUpper(binding.TargetType) + "_ARTIFACT_" + strings.ToUpper(operation)
	meta := AgentAuditMeta{ActionID: request.MCPContext.ActionID, Tool: "codrive.artifact.save", Intent: "artifact." + operation, ResourceType: strings.ToUpper(binding.TargetType), ResourceID: binding.TargetID, ActionType: actionType, SourceApp: request.MCPContext.SourceApp, MCPClientID: request.MCPContext.MCPClientID, ConfirmationMode: request.MCPContext.ConfirmationMode, AuthorizationNote: request.MCPContext.AuthorizationNote, IdempotencyKey: request.MCPContext.IdempotencyKey, TurnID: request.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		artifactCtx := tx.ctx
		if binding.TargetType == "mission" {
			artifactCtx = repo.WithAgentMissionArtifactOwner(artifactCtx, binding.TargetID)
		}
		currentOwner, e := tx.resolveTypedArtifactTarget(types.AgentArtifactTarget{Type: binding.TargetType, ID: binding.TargetID})
		if e != nil {
			return nil, e
		}
		binding = currentOwner
		var result any
		if binding.TargetType == "bug" {
			doc, e := NewBugLogic(tx.ctx, tx.svcCtx).CreateBugDocumentLink(binding.TargetID, types.CreateBugDocumentLinkRequest{Title: agentArtifactTitle(fields.Title, ""), URL: fields.SourceURL})
			if e != nil {
				return nil, e
			}
			result = map[string]any{"document_id": doc.ID, "document_kind": "bug_document", "target": types.AgentArtifactTarget{Type: "bug", ID: binding.TargetID}, "source_url": doc.SourceURL}
		} else {
			mutationRepo, ok := tx.svcCtx.TaskArtifactRepo.(repo.AgentArtifactMutationRepository)
			if !ok {
				return nil, fmt.Errorf("atomic artifact mutation unavailable")
			}
			var record repo.ArtifactRecord
			if id == "" {
				artifactType := "FINAL"
				if fields.ArtifactType != nil {
					artifactType = *fields.ArtifactType
				}
				title := agentArtifactTitle(fields.Title, "document")
				if operation == "create_link" {
					source, parsed, e := normalizeRequirementArtifactLinkURL(fields.SourceURL)
					if e != nil {
						return nil, fmt.Errorf("%w: %v", ErrAgentValidation, e)
					}
					if fields.Title == nil {
						title = parsed.Host
					}
					record, e = mutationRepo.CreateAgentArtifactLink(artifactCtx, repo.CreateLinkArtifactInput{RequirementID: binding.RequirementID, RequirementNodeID: binding.RequirementNodeID, WorkItemID: binding.WorkItemID, ArtifactType: artifactType, Title: title, SourceURL: source, CreatedBy: actor})
					if e != nil {
						return nil, e
					}
				} else {
					draft, b, e := l.prepareInlineArtifact(binding, *fields.ArtifactInfo, fields.Format, title, artifactType)
					if e != nil {
						return nil, e
					}
					registrar, ok := tx.svcCtx.TaskArtifactRepo.(repo.ArtifactDraftRegistrar)
					if !ok {
						return nil, fmt.Errorf("artifact draft registration unavailable")
					}
					record, _, e = registrar.CreateFromDraftObject(artifactCtx, repo.CreateArtifactFromDraftInput{StorageObjectID: draft, ActorUserID: actor, RequirementID: b.RequirementID, ProjectID: b.ProjectID, RequirementNodeID: b.RequirementNodeID, WorkItemID: b.WorkItemID, ArtifactType: artifactType, Format: b.Format, MimeType: b.ExpectedContentType, FileName: b.FileName, Title: title, SizeBytes: b.ExpectedSizeBytes, ChecksumSHA256: b.ExpectedChecksumSHA256})
					if e != nil {
						return nil, e
					}
				}
				if binding.TargetType == "mission" {
					if tx.svcCtx.ArtifactOwnerBindingModel == nil {
						return nil, ErrAgentArtifactNotFound
					}
					if e := tx.svcCtx.ArtifactOwnerBindingModel.EnsureOwner(tx.ctx, record.ID, "mission", binding.TargetID, actor); e != nil {
						return nil, e
					}
				}
			} else {
				if tx.svcCtx.DefaultDB == nil {
					return nil, fmt.Errorf("artifact database unavailable")
				}
				var locked struct{ ID string }
				if e := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("task_artifacts").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND deleted_at IS NULL AND status='ACTIVE'", id).Take(&locked).Error; e != nil {
					if errors.Is(e, gorm.ErrRecordNotFound) {
						return nil, ErrAgentArtifactNotFound
					}
					return nil, e
				}
				record, e = tx.svcCtx.TaskArtifactRepo.Find(tx.ctx, id)
				if e != nil {
					return nil, e
				}
				if e := tx.ensureArtifactTargetOwnership(binding, record); e != nil {
					return nil, e
				}
				if args.ExpectedVersion != agentArtifactVersion(record) {
					return nil, ErrObjectVersionConflict
				}
				if record.ArtifactKind == "LINK" && (fields.ArtifactInfo != nil || operation == "finalize") {
					return nil, fmt.Errorf("%w: links allow title changes only", ErrAgentBusinessRule)
				}
				mutation := repo.AgentArtifactMutation{ArtifactID: id, Title: fields.Title, ArtifactType: fields.ArtifactType, ActorID: actor, WebhookContext: repo.ArtifactWebhookContext{RequirementID: binding.RequirementID, RequirementNodeID: binding.RequirementNodeID, WorkItemID: binding.WorkItemID, TaskID: record.TaskID, ProjectID: binding.ProjectID}}
				if fields.ArtifactInfo != nil {
					if !isAgentArtifactText(record.Format, record.MimeType) {
						return nil, ErrAgentArtifactContentUnsupported
					}
					format := fields.Format
					if format == "" {
						format = record.Format
					}
					draft, b, e := l.prepareInlineArtifact(binding, *fields.ArtifactInfo, format, agentArtifactTitle(fields.Title, record.Title), record.ArtifactType)
					if e != nil {
						return nil, e
					}
					var lock struct{ ID string }
					if e := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("storage_objects").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", draft).Take(&lock).Error; e != nil {
						return nil, e
					}
					mutation.DraftObjectID = draft
					mutation.Format = b.Format
					mutation.MimeType = b.ExpectedContentType
					mutation.FileName = record.FileName
					mutation.SizeBytes = b.ExpectedSizeBytes
					mutation.Checksum = b.ExpectedChecksumSHA256
				}
				beforeType := record.ArtifactType
				record, e = mutationRepo.MutateAgentArtifact(artifactCtx, mutation)
				if e != nil {
					return nil, e
				}
				if operation == "finalize" && binding.TargetType == "work_item" && beforeType != "FINAL" {
					if e := enqueueRequirementArtifactFinalizedEvent(tx.ctx, tx.svcCtx, binding.RequirementID, record.ID, record.Title); e != nil {
						return nil, e
					}
				}
			}
			record, e = tx.svcCtx.TaskArtifactRepo.Find(tx.ctx, record.ID)
			if e != nil {
				return nil, e
			}
			result = map[string]any{"artifact_id": record.ID, "storage_object_id": record.StorageObjectID, "artifact_type": record.ArtifactType, "artifact_kind": record.ArtifactKind, "title": record.Title, "version": agentArtifactVersion(record), "target": types.AgentArtifactTarget{Type: binding.TargetType, ID: binding.TargetID}, "external_sync_status": "pending_or_not_configured"}
			if binding.TargetType == "mission" {
				result.(map[string]any)["external_sync_status"] = "event_consumer_pending"
			}
			if record.ArtifactKind != "LINK" {
				artifactID := record.ID
				tx.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
					if dispatcher, ok := run.svcCtx.TaskArtifactRepo.(repo.ArtifactDraftRegistrar); ok {
						dispatcher.DispatchArtifactFileChange(run.ctx, artifactID)
					}
				})
			}
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: []types.AgentChangeRecord{{Field: "document." + operation, After: result}}}, nil
	})
}
func agentArtifactTitle(title *string, fallback string) string {
	if title == nil {
		return fallback
	}
	return strings.TrimSpace(*title)
}
