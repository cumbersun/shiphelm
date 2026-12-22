package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

type AgentDeletePlan struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Version  string `json:"version"`
	Children int    `json:"children"`
	WikiID   string `json:"wiki_id,omitempty"`
	WikiName string `json:"wiki_name,omitempty"`
}

func (l *AgentMCPLogic) ObjectDeletePlan(kind, ref string, lock bool) (*AgentDeletePlan, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var id, table string
	var err error
	switch kind {
	case "bug":
		table = "bugs"
		id, err = l.resolveAgentBugRef(ref)
		if err == nil {
			err = l.lifecycle.EnsureBugReadable(id)
		}
	case "project":
		table = "projects"
		id, err = l.resolveAgentProjectRef(ref)
		if err == nil {
			err = l.lifecycle.EnsureProjectReadable(id)
		}
	default:
		return nil, ErrAgentValidation
	}
	if err != nil {
		return nil, err
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	var current struct {
		ID        string
		UpdatedAt time.Time
	}
	query := db.Table(table).Select("id,updated_at").Where("id=? AND deleted_at IS NULL", id)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err = query.Take(&current).Error; err != nil {
		return nil, err
	}
	plan := &AgentDeletePlan{ID: current.ID}
	children := []string{}
	if kind == "bug" {
		bug, e := l.svcCtx.BugsModel.FindOne(l.ctx, id)
		if e != nil {
			return nil, e
		}
		plan.Number, plan.Title = bug.BugNo, bug.Title
		children, err = l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, id)
	} else {
		project, e := l.svcCtx.ProjectRepo.Get(l.ctx, id)
		if e != nil {
			return nil, e
		}
		plan.Number, plan.Title = formatProjectNo(project.ProjectNo), project.Name
		// Native deletion also removes project membership and relationship rows.
		err = db.Raw("SELECT 'member:' || id::text AS child FROM project_members WHERE project_id=? AND deleted_at IS NULL UNION ALL SELECT 'relation:' || id::text FROM project_relations WHERE (project_id=? OR target_id=?) AND deleted_at IS NULL", id, id, id).Scan(&children).Error
		if err == nil && l.svcCtx.KnowledgeMappingRepo != nil {
			mapping, e := repo.NewKnowledgeMappingRepository(db).GetProjectDefault(l.ctx, id)
			if e != nil && !errors.Is(e, repo.ErrKnowledgeMappingNotFound) {
				return nil, e
			}
			if mapping.Enabled {
				plan.WikiID, plan.WikiName = mapping.WikiID, mapping.WikiName
			}
		}
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(children)
	plan.Children = len(children)
	data, err := json.Marshal([]any{kind, plan, current.UpdatedAt.UTC().Format(time.RFC3339Nano), children})
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	plan.Version = hex.EncodeToString(digest[:])
	return plan, nil
}

func (l *AgentMCPLogic) DeletePageObject(kind, id string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if req == nil || (kind != "bug" && kind != "project") {
		return nil, ErrAgentValidation
	}
	intent := kind + ".delete"
	if err := validateAgentWriteRequest(req, "codrive."+intent); err != nil {
		return nil, err
	}
	var a struct {
		ID      string `json:"id"`
		Version string `json:"expected_version"`
		WikiID  string `json:"wiki_id,omitempty"`
	}
	if err := decodeAgentArguments(req.Arguments, &a); err != nil {
		return nil, err
	}
	if uuid.Validate(id) != nil || a.ID != id || len(a.Version) != 64 {
		return nil, ErrAgentValidation
	}
	meta := pageOperationMeta(req.MCPContext, id, strings.ToUpper(kind), intent, "AGENT_"+strings.ToUpper(kind)+"_DELETE")
	var executed bool
	mutate := func(tx *AgentMCPLogic) (map[string]any, error) {
		p, err := tx.ObjectDeletePlan(kind, id, true)
		if err != nil {
			return nil, err
		}
		if p.Version != a.Version || p.WikiID != a.WikiID {
			return nil, ErrObjectVersionConflict
		}
		if kind == "bug" {
			native := NewBugLogic(tx.ctx, tx.svcCtx)
			native.strictRelatedWrites = true
			native.afterCommit = tx.lifecycle.afterCommit
			err = native.Delete(id)
		} else {
			if p.WikiID != "" && tx.svcCtx.NexusClient == nil {
				return nil, fmt.Errorf("%w: 项目知识库服务未配置", ErrAgentBusinessRule)
			}
			executed = true
			_, err = tx.lifecycle.deleteProjectWithWiki(id, p.WikiID)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "number": p.Number, "title": p.Title, "deleted": true, "children": p.Children}, nil
	}
	if kind == "project" && a.WikiID != "" {
		actor, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		// Persist the intent first. An ambiguous Nexus outcome must never issue a second delete.
		return l.agentExternalOperation(meta, actor, kind+":"+id, a.Version, a.Version, 0, func(string) (agentExternalOutcome, error) {
			var result map[string]any
			err := l.lifecycle.withAtomicModelTransaction(func(native *LifecycleAPILogic) error {
				tx := *l
				tx.lifecycle = native
				tx.svcCtx = native.svcCtx
				var e error
				result, e = mutate(&tx)
				return e
			})
			if err != nil && !executed {
				return agentExternalOutcome{State: "failed", Result: map[string]any{"code": ClassifyAgentMCPError(err).Code}}, nil
			}
			return agentExternalOutcome{State: "succeeded", Result: result}, err
		}, nil)
	}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		result, err := mutate(tx)
		if err != nil {
			return nil, err
		}
		return pageOperationResult(meta, result, []types.AgentChangeRecord{{Field: "deleted", Before: false, After: true}}), nil
	})
}
