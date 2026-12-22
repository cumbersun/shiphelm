package logic

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gorm.io/gorm"
)

const stakeholderDocumentEntityType = "project-document"

type projectStakeholderSources struct {
	Documents                  []*model.Attachments
	RequirementLeadBusinessIDs []string
}

// projectStakeholderAnalysisSources keeps requirement lead IDs separate from the
// document inputs. The lead IDs are used for matching after document analysis.
func (l *LifecycleAPILogic) projectStakeholderAnalysisSources(projectID string) (projectStakeholderSources, error) {
	if err := l.checkProjectCollaborationAccess(projectID, true, ""); err != nil {
		return projectStakeholderSources{}, err
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return projectStakeholderSources{}, mapProjectRepoLogicError(err)
	}
	visibleRequirements, err := NewAgentMCPLogic(l.ctx, l.svcCtx).projectVisibleRequirements(projectID, project.SpaceID)
	if err != nil {
		return projectStakeholderSources{}, err
	}
	return loadProjectStakeholderSources(l.ctx, l.svcCtx.AttachmentsModel, l.svcCtx.DefaultDB, visibleRequirements, projectID)
}

func loadProjectStakeholderSources(ctx context.Context, attachments model.AttachmentsModel, db, visibleRequirements *gorm.DB, projectID string) (projectStakeholderSources, error) {
	if attachments == nil || db == nil || visibleRequirements == nil {
		return projectStakeholderSources{}, fmt.Errorf("project stakeholder sources not configured")
	}
	sources := projectStakeholderSources{
		Documents:                  []*model.Attachments{},
		RequirementLeadBusinessIDs: []string{},
	}
	seenLark := map[[3]string]bool{}
	for offset := 0; ; {
		rows, total, err := attachments.FindByEntity(ctx, stakeholderDocumentEntityType, projectID, offset, 100)
		if err != nil {
			return projectStakeholderSources{}, fmt.Errorf("load project documents: %w", err)
		}
		for _, row := range rows {
			if row != nil && row.EntityType == stakeholderDocumentEntityType && row.EntityId == projectID && strings.TrimSpace(row.FileUrl) != "" {
				if link, ok := review.ParseLarkURL(row.FileUrl); ok {
					key := [3]string{link.Host, link.ObjType, link.Token}
					if seenLark[key] {
						continue
					}
					seenLark[key] = true
				}
				sources.Documents = append(sources.Documents, row)
			}
		}
		offset += len(rows)
		if len(rows) == 0 || int64(offset) >= total {
			break
		}
	}
	if err := db.WithContext(ctx).Table("requirements AS r").
		Where("r.project_id = ? AND r.deleted_at IS NULL", projectID).
		Where("r.id IN (?)", visibleRequirements).
		Where("r.lead_business_id IS NOT NULL").
		Distinct().Order("r.lead_business_id").
		Pluck("r.lead_business_id", &sources.RequirementLeadBusinessIDs).Error; err != nil {
		return projectStakeholderSources{}, fmt.Errorf("load linked requirement lead businesses: %w", err)
	}
	return sources, nil
}

// mergeProjectStakeholderBusinesses returns only new, selectable collaboration
// lines. Existing collaboration records stay outside the proposed changes.
func mergeProjectStakeholderBusinesses(requirementLeads, documentMatches, existing []string, catalog []CollaborationBusinessOption, projectLead string) []string {
	allowed := make(map[string]CollaborationBusinessOption, len(catalog))
	for _, item := range catalog {
		allowed[item.ID] = item
	}
	seen := make(map[string]bool, len(existing)+1)
	seen[projectLead] = true
	for _, id := range existing {
		seen[id] = true
	}

	result := []string{}
	for _, candidates := range [][]string{requirementLeads, documentMatches} {
		for _, id := range candidates {
			if id == "" || seen[id] || allowed[id].ID == "" {
				continue
			}
			result = append(result, id)
			seen[id] = true
		}
	}
	// Only collapse new second-level suggestions when their actual parent is covered.
	return slices.DeleteFunc(result, func(id string) bool {
		parent := allowed[id].parentID
		return parent != "" && seen[parent]
	})
}
