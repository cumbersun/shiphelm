package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

// Child routes pass a fixed domain and collection. Identifiers alone cannot select a different owner.
type AgentChildRemoval struct {
	OwnerID      string `json:"owner_id"`
	OwnerNumber  string `json:"owner_number"`
	OwnerTitle   string `json:"owner_title"`
	ChildID      string `json:"child_id"`
	ChildTitle   string `json:"child_title"`
	Version      string `json:"version"`
	fileArtifact bool
}

func (l *AgentMCPLogic) childRemovalOwner(kind, ref string) (string, string, string, error) {
	switch kind {
	case "requirement":
		id, err := l.resolveAgentRequirementRef(ref)
		if err != nil {
			return "", "", "", err
		}
		if err = l.lifecycle.EnsureRequirementReadable(id); err != nil {
			return "", "", "", err
		}
		r, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, id)
		if err != nil {
			return "", "", "", err
		}
		return id, r.RequirementNo, r.Title, nil
	case "bug":
		id, err := l.resolveAgentBugRef(ref)
		if err != nil {
			return "", "", "", err
		}
		if err = l.lifecycle.EnsureBugReadable(id); err != nil {
			return "", "", "", err
		}
		r, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
		if err != nil {
			return "", "", "", err
		}
		return id, r.BugNo, r.Title, nil
	case "project":
		id, err := l.resolveAgentProjectRef(ref)
		if err != nil {
			return "", "", "", err
		}
		if err = l.lifecycle.EnsureProjectReadable(id); err != nil {
			return "", "", "", err
		}
		r, err := l.svcCtx.ProjectRepo.Get(l.ctx, id)
		if err != nil {
			return "", "", "", err
		}
		return id, formatProjectNo(r.ProjectNo), r.Name, nil
	case "mission":
		id, err := l.resolveAgentMissionRef(ref)
		if err != nil {
			return "", "", "", err
		}
		r, err := NewMissionService(l.ctx, l.svcCtx).Get(id)
		if err != nil {
			return "", "", "", err
		}
		return id, r.MissionNo, r.Title, nil
	}
	return "", "", "", ErrAgentValidation
}

func (l *AgentMCPLogic) ChildRemovalPlan(owner, kind, ref, childID string, lock bool) (*AgentChildRemoval, error) {
	if uuid.Validate(childID) != nil {
		return nil, fmt.Errorf("%w: child ID must be a stable UUID", ErrAgentValidation)
	}
	id, no, title, err := l.childRemovalOwner(owner, ref)
	if err != nil {
		return nil, err
	}
	p := &AgentChildRemoval{OwnerID: id, OwnerNumber: no, OwnerTitle: title, ChildID: childID}
	table := ""
	switch {
	case kind == "attachment" && (owner == "requirement" || owner == "project" || owner == "bug"):
		table = "attachments"
	case kind == "document" && owner == "requirement":
		table = "documents"
	case kind == "document" && owner == "bug":
		table = "bug_documents"
	case kind == "artifact" && (owner == "requirement" || owner == "mission"):
		table = "task_artifacts"
	default:
		return nil, ErrAgentValidation
	}
	// Bind the PostgreSQL row revision. The read connection and transaction may
	// decode the same SQL timestamp with different Go time zones.
	var row struct{ Revision string }
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).Select("xmin::text AS revision").Where("id = ?", childID)
	if table == "documents" {
		query = query.Where("deleted_at IS NULL")
	}
	if table == "task_artifacts" {
		query = query.Where("deleted_at IS NULL AND status = ?", "ACTIVE")
	}
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Take(&row).Error; err != nil {
		return nil, err
	}
	var assetID, nodeID string
	switch table {
	case "attachments":
		a, e := l.svcCtx.AttachmentsModel.FindOne(l.ctx, childID)
		if e != nil {
			return nil, e
		}
		if a.EntityType != owner || a.EntityId != id {
			return nil, ErrAgentArtifactNotFound
		}
		p.ChildTitle = a.FileName
	case "documents":
		a, n, e := l.lifecycle.findRequirementDocumentAsset(id, childID)
		if errors.Is(e, errRequirementDocumentNotFound) || errors.Is(e, errRequirementDocumentNodeNotFound) {
			return nil, ErrAgentArtifactNotFound
		}
		if e != nil {
			return nil, e
		}
		d, e := l.svcCtx.DocumentsModel.FindOne(l.ctx, childID)
		if e != nil {
			return nil, e
		}
		p.ChildTitle = d.Title
		assetID, nodeID = a.Id, n.Id
	case "bug_documents":
		store := resolveBugDocumentStore(nil, l.svcCtx)
		if store == nil {
			return nil, repo.ErrTaskRepositoryNotConfigured
		}
		d, e := store.Find(l.ctx, childID)
		if e != nil {
			return nil, e
		}
		if d.BugID != id {
			return nil, ErrAgentArtifactNotFound
		}
		p.ChildTitle = d.Title
	case "task_artifacts":
		a, e := l.svcCtx.TaskArtifactRepo.Find(l.ctx, childID)
		if e != nil {
			return nil, e
		}
		if owner == "mission" {
			if e := NewMissionArtifactService(l.ctx, l.svcCtx).ensureMissionArtifactAccessible(a, id); e != nil {
				return nil, e
			}
		} else if a.RequirementNodeID == "" {
			if a.RequirementID != id || a.WorkItemID != "" || a.TaskID != "" {
				return nil, ErrAgentArtifactNotFound
			}
		} else {
			n, e := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, a.RequirementNodeID)
			if e != nil {
				return nil, e
			}
			if n.RequirementId != id {
				return nil, ErrAgentArtifactNotFound
			}
		}
		p.fileArtifact = strings.EqualFold(a.ArtifactKind, "FILE")
		p.ChildTitle = a.Title
		if p.ChildTitle == "" {
			p.ChildTitle = a.FileName
		}
	}
	b, err := json.Marshal([]any{owner, kind, p, row.Revision, assetID, nodeID})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	p.Version = hex.EncodeToString(sum[:])
	return p, nil
}

func (l *AgentMCPLogic) RemoveAgentChild(owner, kind, id, childID string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if err := validateAgentWriteRequest(req, "codrive.artifact.delete"); err != nil {
		return nil, err
	}
	var a struct {
		Owner   types.AgentArtifactTarget `json:"target"`
		ID      string                    `json:"id"`
		Kind    string                    `json:"child_kind"`
		Version string                    `json:"expected_version"`
	}
	if err := decodeAgentArguments(req.Arguments, &a); err != nil {
		return nil, err
	}
	if uuid.Validate(id) != nil || uuid.Validate(childID) != nil || a.Owner.Type != owner || a.Owner.ID != id || a.Kind != kind || a.ID != childID || len(a.Version) != 64 {
		return nil, ErrAgentValidation
	}
	meta := pageOperationMeta(req.MCPContext, childID, strings.ToUpper(kind), "artifact.delete", "AGENT_"+strings.ToUpper(owner+"_"+kind)+"_REMOVE")
	if owner == "requirement" {
		meta.RequirementID = id
	}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		p, err := tx.ChildRemovalPlan(owner, kind, id, childID, true)
		if err != nil {
			return nil, err
		}
		if p.Version != a.Version {
			return nil, ErrObjectVersionConflict
		}
		switch {
		case kind == "attachment":
			err = NewAttachmentLogic(tx.ctx, tx.svcCtx).Delete(childID)
		case kind == "document" && owner == "bug":
			_, err = NewBugLogic(tx.ctx, tx.svcCtx).DeleteBugDocument(id, childID)
		case kind == "document" && owner == "requirement":
			var assetID string
			_, assetID, err = tx.lifecycle.deleteRequirementDocumentInTx(id, childID)
			if err == nil {
				tx.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
					dispatchContextFileChange(run.ctx, run.svcCtx, "requirement_asset", assetID)
				})
			}
		case kind == "artifact" && owner == "mission":
			err = NewMissionArtifactService(tx.ctx, tx.svcCtx).Delete(id, childID)
		case kind == "artifact" && owner == "requirement":
			_, err = NewTaskArtifactLogic(tx.ctx, tx.svcCtx).DeleteByRequirement(id, childID)
		default:
			return nil, ErrAgentValidation
		}
		if err != nil {
			return nil, err
		}
		if p.fileArtifact {
			tx.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
				if dispatcher, ok := run.svcCtx.TaskArtifactRepo.(repo.ArtifactDraftRegistrar); ok {
					dispatcher.DispatchArtifactFileChange(run.ctx, childID)
				}
			})
		}
		return pageOperationResult(meta, map[string]any{"target": a.Owner, "id": childID, "title": p.ChildTitle, "child_kind": kind, "deleted": true}, []types.AgentChangeRecord{{Field: "deleted", Before: false, After: true}}), nil
	})
}
