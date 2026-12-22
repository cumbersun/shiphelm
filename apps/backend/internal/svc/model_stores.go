package svc

import (
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"

	"gorm.io/gorm"
)

// ModelStores 封装与 DefaultDB（GORM）共 *sql.DB 池的 goctl 生成 Model，以及 TaskRepo。
type ModelStores struct {
	UsersModel                   model.UsersModel
	UserRolesModel               model.UserRolesModel
	RolesModel                   model.RolesModel
	SkillsModel                  model.SkillsModel
	SkillGrantsModel             model.SkillGrantsModel
	DocumentsModel               model.DocumentsModel
	DocumentHistoriesModel       model.DocumentHistoriesModel
	ParentBusinessInfoModel      model.ParentBusinessInfoModel
	ProjectsModel                model.ProjectsModel
	RequirementsModel            model.RequirementsModel
	RequirementParticipantsModel model.RequirementParticipantsModel
	RequirementRelationsModel    model.RequirementRelationsModel
	RequirementPhasesModel       model.RequirementPhasesModel
	RequirementNodesModel        model.RequirementNodesModel
	RequirementTasksModel        model.RequirementTasksModel
	RequirementAssetsModel       model.RequirementAssetsModel
	StorageObjectsModel          model.StorageObjectsModel
	ActivityAttachmentsModel     model.ActivityAttachmentsModel
	TaskArtifactsModel           model.TaskArtifactsModel
	QueryViewModel               model.QueryViewModel
	QueryViewMembersModel        model.QueryViewMembersModel
	QueryViewQuickFilterModel    model.QueryViewQuickFilterModel
	QueryViewPinsModel           model.QueryViewPinsModel
	ViewSpacesModel              model.ViewSpacesModel
	WorkItemsModel               model.WorkItemsModel
	WorkbenchRepo                repo.WorkbenchRepository
	WorkbenchBoardRepo           repo.WorkbenchBoardRepository
	// 权限相关 Model
	UserGroupMembersModel             model.UserGroupMembersModel
	BusinessUserGroupPermissionsModel model.BusinessUserGroupPermissionsModel
	PermissionGroupItemsModel         model.PermissionGroupItemsModel
	PermissionItemsModel              model.PermissionItemsModel
	LarkDepartmentAliasesModel        model.LarkDepartmentAliasesModel
	TaskRepo                          repo.TaskRepository
	RequirementTemplateRepo           repo.RequirementTemplateRepository // TODO: 待实现
	// 审计相关 Model
	AuditLogsModel  model.AuditLogsModel
	AuditRulesModel model.AuditRulesModel
	// 网关配置 Model
	GatewayConfigsModel model.GatewayConfigsModel
	// MCP 配置 Model
	MCPServerConfigsModel model.MCPServerConfigsModel
	// Bug 管理 Model
	BugsModel         model.BugsModel
	BugBusinessModel  model.BugBusinessModel
	BugWorkItemsModel model.BugWorkItemsModel
	// 通用附件与枚举 Model
	AttachmentsModel          model.AttachmentsModel
	EnumConfigsModel          model.EnumConfigsModel
	MissionsModel             *model.MissionModel
	IterationModel            *model.IterationModel
	TaskOwnerBindingModel     model.TaskOwnerBindingStore
	ArtifactOwnerBindingModel model.ArtifactOwnerBindingStore
	ResourcePoolProfilesRepo  repo.ResourcePoolProfileRepository
	ResourcePoolSyncRunsRepo  repo.ResourcePoolSyncRunRepository
}

// NewModelStores 基于与 GORM 共池的连接初始化全部 Model 与 TaskRepo。
func NewModelStores(conn sqladapter.ModelConn, db *gorm.DB, excludedWorkbenchSpaceIDs ...string) ModelStores {
	s := ModelStores{
		UsersModel:                   model.NewUsersModel(conn),
		UserRolesModel:               model.NewUserRolesModel(conn),
		RolesModel:                   model.NewRolesModel(conn),
		SkillsModel:                  model.NewSkillsModel(conn),
		SkillGrantsModel:             model.NewSkillGrantsModel(conn),
		DocumentsModel:               model.NewDocumentsModel(conn),
		DocumentHistoriesModel:       model.NewDocumentHistoriesModel(conn),
		ParentBusinessInfoModel:      model.NewParentBusinessInfoModel(conn),
		ProjectsModel:                model.NewProjectsModel(conn),
		RequirementsModel:            model.NewRequirementsModel(conn),
		RequirementParticipantsModel: model.NewRequirementParticipantsModel(conn),
		RequirementRelationsModel:    model.NewRequirementRelationsModel(conn),
		RequirementPhasesModel:       model.NewRequirementPhasesModel(conn),
		RequirementNodesModel:        model.NewRequirementNodesModel(conn),
		RequirementTasksModel:        model.NewRequirementTasksModel(conn),
		RequirementAssetsModel:       model.NewRequirementAssetsModel(conn),
		StorageObjectsModel:          model.NewStorageObjectsModel(conn),
		ActivityAttachmentsModel:     model.NewActivityAttachmentsModel(conn),
		TaskArtifactsModel:           model.NewTaskArtifactsModel(conn),
		QueryViewModel:               model.NewQueryViewModel(conn),
		QueryViewMembersModel:        model.NewQueryViewMembersModel(conn),
		QueryViewQuickFilterModel:    model.NewQueryViewQuickFilterModel(conn),
		QueryViewPinsModel:           model.NewQueryViewPinsModel(conn),
		ViewSpacesModel:              model.NewViewSpacesModel(conn),
		WorkItemsModel:               model.NewWorkItemsModel(conn),
		WorkbenchRepo:                repo.NewWorkbenchRepository(db),
		WorkbenchBoardRepo:           repo.NewWorkbenchBoardRepository(db, excludedWorkbenchSpaceIDs...),
		// 初始化权限相关 Model
		UserGroupMembersModel:             model.NewUserGroupMembersModel(conn),
		BusinessUserGroupPermissionsModel: model.NewBusinessUserGroupPermissionsModel(conn),
		PermissionGroupItemsModel:         model.NewPermissionGroupItemsModel(conn),
		PermissionItemsModel:              model.NewPermissionItemsModel(conn),
		LarkDepartmentAliasesModel:        model.NewLarkDepartmentAliasesModel(conn),
		// 初始化审计相关 Model
		AuditLogsModel:  model.NewAuditLogsModel(conn),
		AuditRulesModel: model.NewAuditRulesModel(conn),
		// 初始化网关配置 Model
		GatewayConfigsModel: model.NewGatewayConfigsModel(conn),
		// 初始化 MCP 配置 Model
		MCPServerConfigsModel: model.NewMCPServerConfigsModel(conn),
		// 初始化 Bug 管理 Model
		BugsModel:         model.NewBugsModel(conn),
		BugBusinessModel:  model.NewBugBusinessModel(conn),
		BugWorkItemsModel: model.NewBugWorkItemsModel(conn),
		// 初始化通用附件与枚举 Model
		AttachmentsModel:          model.NewAttachmentsModel(conn),
		EnumConfigsModel:          model.NewEnumConfigsModel(conn),
		MissionsModel:             model.NewMissionModel(db),
		IterationModel:            model.NewIterationModel(db),
		ResourcePoolProfilesRepo:  repo.NewResourcePoolProfileRepository(db),
		ResourcePoolSyncRunsRepo:  repo.NewResourcePoolSyncRunRepository(db),
		TaskOwnerBindingModel:     model.NewTaskOwnerBindingModel(db),
		ArtifactOwnerBindingModel: model.NewArtifactOwnerBindingModel(db),
	}
	s.TaskRepo = repo.NewModelTaskRepository(
		conn,
		s.RequirementTasksModel,
		s.RequirementsModel,
		s.RequirementPhasesModel,
		s.RequirementNodesModel,
		s.SkillsModel,
		s.DocumentsModel,
		s.DocumentHistoriesModel,
		s.RequirementAssetsModel,
	)
	s.RequirementTemplateRepo = repo.NewModelRequirementTemplateRepository(conn)
	return s
}
