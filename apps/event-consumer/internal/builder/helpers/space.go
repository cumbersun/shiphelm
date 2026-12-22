package helpers

import (
	"gateai_aicp/apps/event-consumer/internal/builder"
)

// SpaceContext holds resolved space information.
type SpaceContext struct {
	SpaceID     string
	SpaceName   string
	ProjectID   string
	ProjectName string
}

// ResolveSpaceFromRequirement walks requirement → projects → spaces.
func ResolveSpaceFromRequirement(bctx *builder.BuilderContext, requirementID string) (*SpaceContext, error) {
	var sc SpaceContext
	err := bctx.DB.Table("requirements").
		Select("projects.id as project_id, projects.name as project_name, spaces.id as space_id, spaces.name as space_name").
		Joins("LEFT JOIN projects ON projects.id = requirements.project_id").
		Joins("LEFT JOIN spaces ON spaces.id = projects.space_id").
		Where("requirements.id = ?", requirementID).
		Row().Scan(&sc.ProjectID, &sc.ProjectName, &sc.SpaceID, &sc.SpaceName)
	if err != nil {
		return nil, err
	}
	return &sc, nil
}

// ResolveSpaceFromProject walks project → space.
func ResolveSpaceFromProject(bctx *builder.BuilderContext, projectID string) (*SpaceContext, error) {
	var sc SpaceContext
	err := bctx.DB.Table("projects").
		Select("projects.id, projects.name, spaces.id as space_id, spaces.name").
		Joins("LEFT JOIN spaces ON spaces.id = projects.space_id").
		Where("projects.id = ?", projectID).
		Row().Scan(&sc.ProjectID, &sc.ProjectName, &sc.SpaceID, &sc.SpaceName)
	if err != nil {
		return nil, err
	}
	return &sc, nil
}

// ResolveSpaceFromTask walks task → requirement_nodes → requirements → projects → spaces.
func ResolveSpaceFromTask(bctx *builder.BuilderContext, taskID string) (*SpaceContext, error) {
	var sc SpaceContext
	err := bctx.DB.Table("requirement_tasks").
		Select("p.id as project_id, p.name as project_name, s.id as space_id, s.name as space_name").
		Joins("JOIN requirement_nodes rn ON rn.id = requirement_tasks.requirement_node_id").
		Joins("JOIN requirements r ON r.id = rn.requirement_id").
		Joins("JOIN projects p ON p.id = r.project_id").
		Joins("JOIN spaces s ON s.id = p.space_id").
		Where("requirement_tasks.id = ?", taskID).
		Row().Scan(&sc.ProjectID, &sc.ProjectName, &sc.SpaceID, &sc.SpaceName)
	if err != nil {
		return nil, err
	}
	return &sc, nil
}
