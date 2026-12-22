package types

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// StringOrSlice unmarshals either a JSON string or a JSON array into []string.
type StringOrSlice []string

func (s *StringOrSlice) UnmarshalJSON(data []byte) error {
	if len(data) == 0 {
		*s = nil
		return nil
	}
	if data[0] == '"' {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v == "" {
			*s = nil
		} else {
			*s = []string{v}
		}
		return nil
	}
	if data[0] == '[' {
		var v []string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = v
		return nil
	}
	*s = nil
	return nil
}

type LifecycleRequirementStatus string

const (
	LifecycleRequirementStatusInProgress LifecycleRequirementStatus = "in_progress"
	LifecycleRequirementStatusCompleted  LifecycleRequirementStatus = "completed"
	LifecycleRequirementStatusTerminated LifecycleRequirementStatus = "terminated"
	LifecycleRequirementStatusSuspended  LifecycleRequirementStatus = "suspended"
)

type LifecycleProject struct {
	ID                  string                      `json:"id"`
	ProjectKey          string                      `json:"projectKey"`
	ProjectNo           string                      `json:"projectNo"`
	ProjectCode         string                      `json:"projectCode,omitempty"`
	ProjectSource       string                      `json:"projectSource,omitempty"`
	FiscalQuarter       string                      `json:"fiscalQuarter,omitempty"`
	Name                string                      `json:"name"`
	Description         string                      `json:"description,omitempty"`
	Background          string                      `json:"background,omitempty"`
	IncludeScope        string                      `json:"includeScope,omitempty"`
	ExcludeScope        string                      `json:"excludeScope,omitempty"`
	BusinessGoal        string                      `json:"businessGoal,omitempty"`
	Positioning         string                      `json:"positioning,omitempty"`
	BenefitAchievement  string                      `json:"benefitAchievement,omitempty"`
	HealthStatus        string                      `json:"healthStatus,omitempty"`
	ProjectLevel        string                      `json:"projectLevel,omitempty"`
	ProgressDescription string                      `json:"progressDescription,omitempty"`
	Milestone           string                      `json:"milestone,omitempty"`
	SpaceID             string                      `json:"spaceId,omitempty"`
	SpaceName           string                      `json:"spaceName,omitempty"`
	BusinessID          string                      `json:"businessId,omitempty"`
	LeadBusinessID      string                      `json:"leadBusinessId,omitempty"`
	BusinessIDs         []string                    `json:"businessIds"`
	BusinessName        string                      `json:"businessName,omitempty"`
	OwnerUserID         string                      `json:"owner_user_id,omitempty"`
	OwnerUserIDs        []string                    `json:"ownerUserId,omitempty"`
	Owner               *LifecycleProjectOwner      `json:"owner,omitempty"`
	Owners              []LifecycleProjectOwner     `json:"owners,omitempty"`
	ProjectType         string                      `json:"projectType,omitempty"`
	Priority            string                      `json:"priority,omitempty"`
	Status              string                      `json:"status"`
	PlannedDeliveryDate *int64                      `json:"plannedDeliveryDate"`
	PlannedClosedDate   *int64                      `json:"plannedClosedDate"`
	ApprovalDate        *int64                      `json:"approvalDate"`
	ClosedDate          *int64                      `json:"closedDate"`
	ProjectClosed       bool                        `json:"projectClosed"`
	Members             []LifecycleProjectRoleGroup `json:"members"`
	Tags                []Tag                       `json:"tags"`
	RelatedProjectIDs   []string                    `json:"relatedProjectIds"`
	RequirementCount    int64                       `json:"requirementCount"`
	KnowledgeBaseID     string                      `json:"knowledgeBaseId,omitempty"`
	WikiID              string                      `json:"wikiId,omitempty"`
	NexusWikiID         string                      `json:"nexusWikiId,omitempty"`
	CreatedAt           int64                       `json:"createdAt"`
	UpdatedAt           int64                       `json:"updatedAt"`
}

type LifecycleProjectRoleGroup struct {
	RoleID     string                     `json:"roleId"`
	RoleKey    string                     `json:"roleKey"`
	RoleName   string                     `json:"roleName"`
	MemberType string                     `json:"memberType"`
	Users      []LifecycleProjectRoleUser `json:"users"`
}

type LifecycleProjectMemberResponse struct {
	RoleID   string                    `json:"roleId"`
	RoleKey  string                    `json:"roleKey"`
	RoleName string                    `json:"roleName"`
	User     *LifecycleProjectRoleUser `json:"user"`
}

type LifecycleProjectRoleUser struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	UserKey    string `json:"userKey"`
	Username   string `json:"username"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Department string `json:"department,omitempty"`
	IsPrimary  bool   `json:"isPrimary"`
	JoinedAt   int64  `json:"joinedAt"`
	MemberType string `json:"memberType,omitempty"`
}

type LifecycleProjectOwner struct {
	ID         string `json:"id"`
	UserKey    string `json:"userKey,omitempty"`
	Username   string `json:"username"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Department string `json:"department,omitempty"`
}

type LifecycleProjectsResponse struct {
	List []LifecycleProject `json:"list"`
}

type LifecycleProjectSummaryResponse struct {
	TotalProjects          int `json:"totalProjects"`
	ParticipantCount       int `json:"participantCount"`
	CompletedProjects      int `json:"completedProjects"`
	MyParticipatedProjects int `json:"myParticipatedProjects"`
}

type CreateLifecycleProjectRequest struct {
	Name                string                                  `json:"name"`
	Description         string                                  `json:"description"`
	Status              string                                  `json:"status,omitempty"`
	SpaceID             string                                  `json:"spaceId"`
	BusinessID          string                                  `json:"businessId"`
	BusinessIDs         []string                                `json:"businessIds,omitempty"`
	LeadBusinessID      string                                  `json:"leadBusinessId,omitempty"`
	ProjectSource       string                                  `json:"projectSource,omitempty"`
	Background          string                                  `json:"background,omitempty"`
	IncludeScope        string                                  `json:"includeScope,omitempty"`
	ExcludeScope        string                                  `json:"excludeScope,omitempty"`
	BusinessGoal        string                                  `json:"businessGoal,omitempty"`
	Positioning         string                                  `json:"positioning,omitempty"`
	OwnerUserID         StringOrSlice                           `json:"ownerUserId,omitempty"`
	ProjectType         string                                  `json:"projectType,omitempty"`
	Priority            string                                  `json:"priority,omitempty"`
	HealthStatus        string                                  `json:"healthStatus,omitempty"`
	ProjectLevel        string                                  `json:"projectLevel,omitempty"`
	ProgressDescription string                                  `json:"progressDescription,omitempty"`
	Milestone           string                                  `json:"milestone,omitempty"`
	PlannedDeliveryDate *LifecycleDateTimeInput                 `json:"plannedDeliveryDate,omitempty"`
	PlannedClosedDate   *LifecycleDateTimeInput                 `json:"plannedClosedDate,omitempty"`
	ApprovalDate        *LifecycleDateTimeInput                 `json:"approvalDate,omitempty"`
	Members             []CreateLifecycleProjectMemberRoleGroup `json:"members,omitempty"`
	RelatedProjectIDs   []string                                `json:"relatedProjectIds,omitempty"`
	// Tags 为标签名称列表（与 PUT /api/projects/:id/tags 的 names 语义一致），创建时解析/建标后写入关联。
	Tags            []string `json:"tags,omitempty"`
	KnowledgeBaseID string   `json:"knowledgeBaseId,omitempty"`
}

type CreateLifecycleProjectMemberRoleGroup struct {
	RoleKey    string   `json:"roleKey"`
	MemberType string   `json:"memberType"`
	Users      []string `json:"users"`
}

type LifecycleProjectCreateResponse struct {
	ID                  string                  `json:"id"`
	ProjectKey          string                  `json:"projectKey"`
	ProjectNo           string                  `json:"projectNo,omitempty"`
	ProjectCode         string                  `json:"projectCode,omitempty"`
	ProjectSource       string                  `json:"projectSource,omitempty"`
	FiscalQuarter       string                  `json:"fiscalQuarter,omitempty"`
	Name                string                  `json:"name"`
	Description         string                  `json:"description,omitempty"`
	Background          string                  `json:"background,omitempty"`
	IncludeScope        string                  `json:"includeScope,omitempty"`
	ExcludeScope        string                  `json:"excludeScope,omitempty"`
	BusinessGoal        string                  `json:"businessGoal,omitempty"`
	Positioning         string                  `json:"positioning,omitempty"`
	BenefitAchievement  string                  `json:"benefitAchievement,omitempty"`
	HealthStatus        string                  `json:"healthStatus,omitempty"`
	ProjectLevel        string                  `json:"projectLevel,omitempty"`
	ProgressDescription string                  `json:"progressDescription,omitempty"`
	Milestone           string                  `json:"milestone,omitempty"`
	LeadBusinessID      string                  `json:"leadBusinessId,omitempty"`
	BusinessID          string                  `json:"businessId"`
	BusinessIDs         []string                `json:"businessIds,omitempty"`
	SpaceID             string                  `json:"spaceId"`
	BusinessName        string                  `json:"businessName,omitempty"`
	OwnerUserID         string                  `json:"owner_user_id,omitempty"`
	OwnerUserIDs        []string                `json:"ownerUserId,omitempty"`
	Owner               *LifecycleProjectOwner  `json:"owner,omitempty"`
	Owners              []LifecycleProjectOwner `json:"owners,omitempty"`
	ProjectType         string                  `json:"projectType,omitempty"`
	Priority            string                  `json:"priority,omitempty"`
	Status              string                  `json:"status"`
	PlannedDeliveryDate *int64                  `json:"plannedDeliveryDate"`
	PlannedClosedDate   *int64                  `json:"plannedClosedDate"`
	ApprovalDate        *int64                  `json:"approvalDate"`
	ClosedDate          *int64                  `json:"closedDate"`
	ProjectClosed       bool                    `json:"projectClosed"`
	RelatedProjectIDs   []string                `json:"relatedProjectIds,omitempty"`
	Tags                []Tag                   `json:"tags,omitempty"`
	KnowledgeBaseID     string                  `json:"knowledgeBaseId,omitempty"`
	WikiID              string                  `json:"wikiId,omitempty"`
	NexusWikiID         string                  `json:"nexusWikiId,omitempty"`
	CreatedAt           int64                   `json:"createdAt"`
	UpdatedAt           int64                   `json:"updatedAt"`
}

// LifecycleProjectNexusEnsureResponse 是 POST /api/projects/:id/nexus-wiki:ensure 的响应。
// Created=true 表示本次新建，false 表示命中已存在的 mapping（幂等）。
type LifecycleProjectNexusEnsureResponse struct {
	ProjectID string `json:"projectId"`
	WikiID    string `json:"wikiId"`
	WikiName  string `json:"wikiName,omitempty"`
	Created   bool   `json:"created"`
}

// LifecycleBusinessNexusEnsureResponse 是 POST /api/businesses/:id/nexus-wiki:ensure 的响应。
// Created=true 表示本次新建，false 表示命中已存在的业务线 Wiki 映射（幂等）。
type LifecycleBusinessNexusEnsureResponse struct {
	BusinessID string `json:"businessId"`
	WikiID     string `json:"wikiId"`
	WikiName   string `json:"wikiName,omitempty"`
	Created    bool   `json:"created"`
}

type PatchLifecycleProjectRequest struct {
	SpaceID             *string           `json:"spaceId,omitempty"`
	Name                *string           `json:"name,omitempty"`
	Description         *string           `json:"description,omitempty"`
	LeadBusinessID      *string           `json:"leadBusinessId,omitempty"`
	ProjectSource       *string           `json:"projectSource,omitempty"`
	FiscalQuarter       *string           `json:"fiscalQuarter,omitempty"`
	Background          *string           `json:"background,omitempty"`
	IncludeScope        *string           `json:"includeScope,omitempty"`
	ExcludeScope        *string           `json:"excludeScope,omitempty"`
	BusinessGoal        *string           `json:"businessGoal,omitempty"`
	Positioning         *string           `json:"positioning,omitempty"`
	BenefitAchievement  *string           `json:"benefitAchievement,omitempty"`
	HealthStatus        *string           `json:"healthStatus,omitempty"`
	ProjectLevel        *string           `json:"projectLevel,omitempty"`
	ProgressDescription *string           `json:"progressDescription,omitempty"`
	Milestone           *string           `json:"milestone,omitempty"`
	BusinessID          *string           `json:"businessId,omitempty"`
	BusinessIDs         *[]string         `json:"businessIds,omitempty"`
	OwnerUserID         *[]string         `json:"ownerUserId,omitempty"`
	ProjectType         *string           `json:"projectType,omitempty"`
	Priority            *string           `json:"priority,omitempty"`
	Status              *string           `json:"status,omitempty"`
	ProjectClosed       *bool             `json:"projectClosed,omitempty"`
	PlannedDeliveryDate LifecycleDateTime `json:"plannedDeliveryDate"`
	PlannedClosedDate   LifecycleDateTime `json:"plannedClosedDate"`
	ApprovalDate        LifecycleDateTime `json:"approvalDate"`
	RelatedProjectIDs   *[]string         `json:"relatedProjectIds,omitempty"`
	KnowledgeBaseID     *string           `json:"knowledgeBaseId,omitempty"`
}

type LifecycleProjectPatchResponse struct {
	ID                  string                  `json:"id"`
	SpaceID             string                  `json:"spaceId,omitempty"`
	ProjectNo           string                  `json:"projectNo,omitempty"`
	ProjectCode         string                  `json:"projectCode,omitempty"`
	ProjectSource       string                  `json:"projectSource,omitempty"`
	FiscalQuarter       string                  `json:"fiscalQuarter,omitempty"`
	Name                string                  `json:"name"`
	Background          string                  `json:"background,omitempty"`
	IncludeScope        string                  `json:"includeScope,omitempty"`
	ExcludeScope        string                  `json:"excludeScope,omitempty"`
	BusinessGoal        string                  `json:"businessGoal,omitempty"`
	Positioning         string                  `json:"positioning,omitempty"`
	BenefitAchievement  string                  `json:"benefitAchievement,omitempty"`
	HealthStatus        string                  `json:"healthStatus,omitempty"`
	ProjectLevel        string                  `json:"projectLevel,omitempty"`
	ProgressDescription string                  `json:"progressDescription,omitempty"`
	Milestone           string                  `json:"milestone,omitempty"`
	LeadBusinessID      string                  `json:"leadBusinessId,omitempty"`
	OwnerUserID         string                  `json:"owner_user_id,omitempty"`
	OwnerUserIDs        []string                `json:"ownerUserId,omitempty"`
	Owner               *LifecycleProjectOwner  `json:"owner,omitempty"`
	Owners              []LifecycleProjectOwner `json:"owners,omitempty"`
	ProjectType         string                  `json:"projectType,omitempty"`
	Priority            string                  `json:"priority,omitempty"`
	PlannedDeliveryDate *int64                  `json:"plannedDeliveryDate"`
	PlannedClosedDate   *int64                  `json:"plannedClosedDate"`
	ApprovalDate        *int64                  `json:"approvalDate"`
	ClosedDate          *int64                  `json:"closedDate"`
	ProjectClosed       bool                    `json:"projectClosed"`
	KnowledgeBaseID     string                  `json:"knowledgeBaseId,omitempty"`
	WikiID              string                  `json:"wikiId,omitempty"`
	NexusWikiID         string                  `json:"nexusWikiId,omitempty"`
	UpdatedAt           int64                   `json:"updatedAt"`
}

type LifecycleProjectRisk struct {
	ID              string                 `json:"id"`
	RiskDescription string                 `json:"riskDescription"`
	RiskLevel       string                 `json:"riskLevel"`
	OwnerUserID     string                 `json:"ownerUserId"`
	Owner           *LifecycleProjectOwner `json:"owner,omitempty"`
	CreatedAt       int64                  `json:"createdAt"`
	UpdatedAt       int64                  `json:"updatedAt"`
}

type LifecycleProjectRisksResponse struct {
	Items []LifecycleProjectRisk `json:"items"`
	Total int64                  `json:"total"`
}

type CreateLifecycleProjectRiskRequest struct {
	RiskDescription string `json:"riskDescription"`
	RiskLevel       string `json:"riskLevel"`
	OwnerUserID     string `json:"ownerUserId"`
}

type LifecycleProjectMembersResponse struct {
	Members  []LifecycleProjectRoleGroup `json:"members"`
	Total    int64                       `json:"total"`
	Page     int                         `json:"page"`
	PageSize int                         `json:"pageSize"`
}

type AddLifecycleProjectMemberRequest struct {
	RoleKey    string   `json:"roleKey"`
	MemberType string   `json:"memberType"`
	Users      []string `json:"users"`
}

type LifecycleProjectMemberCreateResponse struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	UserID    string `json:"userId"`
	RoleID    string `json:"roleId"`
	IsPrimary bool   `json:"isPrimary"`
	JoinedAt  int64  `json:"joinedAt"`
}

type PatchLifecycleProjectMembersRequest struct {
	RoleKey    string   `json:"roleKey"`
	MemberType string   `json:"memberType"`
	Users      []string `json:"users"`
	Action     string   `json:"action,omitempty"` // "replace"(default) | "delete"
}

type LifecycleRequirementMembersResponse struct {
	Members  []LifecycleProjectRoleGroup `json:"members"`
	Total    int64                       `json:"total"`
	Page     int                         `json:"page"`
	PageSize int                         `json:"pageSize"`
}

type AddLifecycleRequirementMemberRequest struct {
	RoleKey    string   `json:"roleKey"`
	MemberType string   `json:"memberType"`
	Users      []string `json:"users"`
}

type LifecycleRequirementMemberCreateResponse struct {
	ID            string `json:"id"`
	RequirementID string `json:"requirementId"`
	UserID        string `json:"userId"`
	RoleID        string `json:"roleId"`
	MemberType    string `json:"memberType"`
	IsPrimary     bool   `json:"isPrimary"`
	JoinedAt      int64  `json:"joinedAt"`
}

type PatchLifecycleRequirementMembersRequest struct {
	RoleKey    string   `json:"roleKey"`
	MemberType string   `json:"memberType"`
	Users      []string `json:"users"`
}

type ParentBusiness struct {
	ID           int64  `json:"id"`
	BusinessID   string `json:"businessId"`
	BusinessName string `json:"businessName"`
	SpaceID      string `json:"spaceId"`
	SpaceName    string `json:"spaceName"`
	CreatedBy    string `json:"createdBy,omitempty"`
	UpdatedBy    string `json:"updatedBy,omitempty"`
	DateCreated  int64  `json:"dateCreated"`
	DateUpdated  int64  `json:"dateUpdated"`
}

// LifecycleSpaceAdminMember 空间管理员成员；列表/详情返回完整字段，创建与 PATCH 写入时仅需传 userId（其余字段可省略）。
type LifecycleSpaceAdminMember struct {
	UserID     string `json:"userId"`
	Username   string `json:"username,omitempty"`
	UserKey    string `json:"userKey,omitempty"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Department string `json:"department,omitempty"`
}

type LifecycleSpace struct {
	ID                 string                      `json:"id"`
	Name               string                      `json:"name"`
	Description        string                      `json:"description"`
	Status             string                      `json:"status"`
	CreatedBy          string                      `json:"createdBy,omitempty"`
	CreatedByName      string                      `json:"createdByName"`
	CreatedByAvatarURL string                      `json:"createdByAvatarUrl,omitempty"`
	CreatedAt          int64                       `json:"createdAt"`
	UpdatedAt          int64                       `json:"updatedAt"`
	IsSpaceAdmin       bool                        `json:"is_space_admin"`
	SpaceAdmins        []LifecycleSpaceAdminMember `json:"spaceAdmins,omitempty"`
}

type LifecycleSpaceBusiness struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ConfiguredAt int64  `json:"configuredAt"`
}

type LifecycleSpaceDetail struct {
	ID                 string                      `json:"id"`
	Name               string                      `json:"name"`
	Description        string                      `json:"description"`
	Status             string                      `json:"status"`
	Business           []LifecycleSpaceBusiness    `json:"business"`
	CreatedBy          string                      `json:"createdBy,omitempty"`
	CreatedByName      string                      `json:"createdByName"`
	CreatedByAvatarURL string                      `json:"createdByAvatarUrl,omitempty"`
	CreatedAt          int64                       `json:"createdAt"`
	UpdatedAt          int64                       `json:"updatedAt"`
	SpaceAdmins        []LifecycleSpaceAdminMember `json:"spaceAdmins,omitempty"`
}

type LifecycleSpacePatchResult struct {
	ID            string                      `json:"id"`
	Name          string                      `json:"name"`
	Description   string                      `json:"description"`
	Status        string                      `json:"status"`
	UpdatedBy     string                      `json:"updatedBy,omitempty"`
	UpdatedByName string                      `json:"updatedByName"`
	UpdatedAt     int64                       `json:"updatedAt"`
	SpaceAdmins   []LifecycleSpaceAdminMember `json:"spaceAdmins,omitempty"`
}

type LifecycleSpacesQuery struct {
	Status   string
	Page     int
	PageSize int
}

type LifecycleSpacesResponse struct {
	List     []LifecycleSpace `json:"list"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

type CreateLifecycleSpaceRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status,omitempty"`
	// SpaceAdmins 若出现在 JSON 中（含空数组），则在创建空间事务内创建 SPACE_ADMIN 组、授权并添加成员，元素仅需 userId；省略该字段则保持旧行为（仅创建空间）。
	SpaceAdmins []LifecycleSpaceAdminMember `json:"spaceAdmins,omitempty"`
}

type PatchLifecycleSpaceRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Status      *string `json:"status,omitempty"`
	// SpaceAdmins 若出现在 JSON 中（含空数组），则在同一事务内与空间字段更新一起，将空间管理员组成员全量替换为该列表（元素仅需 userId）；省略则不修改管理员成员。
	SpaceAdmins []LifecycleSpaceAdminMember `json:"spaceAdmins,omitempty"`
}

type LifecycleBusiness struct {
	ID                    string               `json:"id"`
	SpaceID               string               `json:"spaceId"`
	SpaceName             string               `json:"spaceName"`
	ParentID              string               `json:"parentId,omitempty"`
	Name                  string               `json:"name"`
	Description           string               `json:"description"`
	Status                string               `json:"status"`
	IterationMode         string               `json:"iterationMode"`
	WikiID                string               `json:"wikiId,omitempty"`
	CreatedBy             string               `json:"createdBy,omitempty"`
	CreatedByName         string               `json:"createdByName"`
	UpdatedBy             string               `json:"updatedBy,omitempty"`
	UpdatedByName         string               `json:"updatedByName"`
	CreatedAt             int64                `json:"createdAt"`
	UpdatedAt             int64                `json:"updatedAt"`
	HasChildren           bool                 `json:"hasChildren"`
	Children              []BusinessChild      `json:"children"`
	Modules               []BusinessModule     `json:"modules"`
	Repositories          []BusinessRepository `json:"repositories"`
	CanManageRepositories bool                 `json:"canManageRepositories"`
}

type BusinessRepository struct {
	ID        string   `json:"id"`
	RepoName  string   `json:"repoName"`
	RepoURL   string   `json:"repoUrl"`
	DevTags   []string `json:"devTags"`
	CreatedBy string   `json:"createdBy,omitempty"`
	CreatedAt int64    `json:"createdAt"`
	UpdatedAt int64    `json:"updatedAt"`
}

type AddBusinessRepositoriesRequest struct {
	RepoURLs []string `json:"repoUrls"`
	DevTags  []string `json:"devTags"`
}

type BusinessRepositoriesResponse struct {
	Repositories   []BusinessRepository `json:"repositories"`
	AddedCount     int                  `json:"addedCount,omitempty"`
	DuplicateCount int                  `json:"duplicateCount,omitempty"`
	InvalidCount   int                  `json:"invalidCount,omitempty"`
}

type LifecycleBusinessPatchResult struct {
	ID            string `json:"id"`
	SpaceID       string `json:"spaceId,omitempty"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Status        string `json:"status"`
	IterationMode string `json:"iterationMode"`
	WikiID        string `json:"wikiId,omitempty"`
	UpdatedBy     string `json:"updatedBy,omitempty"`
	UpdatedByName string `json:"updatedByName"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type LifecycleBusinessesQuery struct {
	// Historical filters may include disabled children; creation selectors keep the default.
	IncludeInactiveChildren bool
	SpaceID                 string
	Status                  string
	Keyword                 string
	// ParentID 三态：nil=不限层级；*""=只查一级；*"id"=查指定父级下子级。
	ParentID *string
	Page     int
	PageSize int
}

type LifecycleBusinessesResponse struct {
	List     []LifecycleBusiness `json:"list"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
}

type LifecycleBusinessesTreeQuery struct {
	SpaceID string
}

type LifecycleSpaceBusinessTree struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Status      string              `json:"status"`
	Businesses  []LifecycleBusiness `json:"businesses"`
}

type LifecycleBusinessesTreeResponse struct {
	List []LifecycleSpaceBusinessTree `json:"list"`
}

type CreateLifecycleBusinessRequest struct {
	SpaceID       string `json:"spaceId"`
	ParentID      string `json:"parentId,omitempty"` // 非空表示创建二级业务线，space_id 从父级继承
	Name          string `json:"name"`
	Description   string `json:"description"`
	Status        string `json:"status,omitempty"`
	IterationMode string `json:"iterationMode"`
}

type PatchLifecycleBusinessRequest struct {
	SpaceID       *string `json:"spaceId,omitempty"`
	Name          *string `json:"name,omitempty"`
	Description   *string `json:"description,omitempty"`
	Status        *string `json:"status,omitempty"`
	IterationMode *string `json:"iterationMode,omitempty"`
}

func (r *CreateLifecycleBusinessRequest) UnmarshalJSON(data []byte) error {
	type alias CreateLifecycleBusinessRequest
	aux := struct {
		SpaceIDUpper string `json:"spaceID"`
		*alias
	}{alias: (*alias)(r)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if r.SpaceID == "" {
		r.SpaceID = aux.SpaceIDUpper
	}
	return nil
}

func (r *PatchLifecycleBusinessRequest) UnmarshalJSON(data []byte) error {
	type alias PatchLifecycleBusinessRequest
	aux := struct {
		SpaceIDUpper *string `json:"spaceID"`
		*alias
	}{alias: (*alias)(r)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if r.SpaceID == nil {
		r.SpaceID = aux.SpaceIDUpper
	}
	return nil
}

type ParentBusinessesQuery struct {
	BusinessID string
	SpaceID    string
	Page       int
	PageSize   int
	Paginate   bool
}

type ParentBusinessesResponse struct {
	List     []ParentBusiness `json:"list"`
	Total    int64            `json:"total"`
	Page     int              `json:"page,omitempty"`
	PageSize int              `json:"pageSize,omitempty"`
}

type CreateParentBusinessRequest struct {
	BusinessID   string `json:"businessId"`
	BusinessName string `json:"businessName"`
	SpaceID      string `json:"spaceId"`
	SpaceName    string `json:"spaceName"`
	CreatedBy    string `json:"createdBy,omitempty"`
	UpdatedBy    string `json:"updatedBy,omitempty"`
}

type PatchParentBusinessRequest struct {
	BusinessID   *string `json:"businessId,omitempty"`
	BusinessName *string `json:"businessName,omitempty"`
	SpaceID      *string `json:"spaceId,omitempty"`
	SpaceName    *string `json:"spaceName,omitempty"`
	UpdatedBy    *string `json:"updatedBy,omitempty"`
}

type LifecycleUserRole struct {
	RoleID  string `json:"roleId"`
	RoleKey string `json:"roleKey"`
}

type LifecycleUser struct {
	ID         string              `json:"id"`
	UserKey    string              `json:"userKey"`
	Username   string              `json:"username"`
	AvatarURL  string              `json:"avatarUrl,omitempty"`
	Department string              `json:"department,omitempty"`
	Status     string              `json:"status"`
	Roles      []LifecycleUserRole `json:"roles,omitempty"`
	CreatedAt  int64               `json:"createdAt"`
	UpdatedAt  int64               `json:"updatedAt"`
}

// LifecycleUsersQuery is GET /api/users query (handler fills Paginate from raw query keys).
type LifecycleUsersQuery struct {
	Status  string
	RoleID  string
	RoleKey string
	Keyword string
	// KeywordExact is an internal entity-resolution mode for case-insensitive
	// username/user-key equality. It deliberately excludes department matching.
	KeywordExact bool
	// KeywordContains is an internal query mode used by entity resolution. The
	// public directory keeps its existing prefix-search behavior.
	KeywordContains bool
	Page            int
	PageSize        int
	Paginate        bool
}

type LifecycleUsersResponse struct {
	List     []LifecycleUser `json:"list"`
	Total    int64           `json:"total"`
	Page     int             `json:"page,omitempty"`
	PageSize int             `json:"pageSize,omitempty"`
}

// ScheduledUsersQuery is GET /api/scheduled-users. It lists users who have a
// work item planned inside [StartDate, EndDate], and is separate from the user directory.
type ScheduledUsersQuery struct {
	StartDate string
	EndDate   string
}

type LifecycleSkillLibraryItem struct {
	ID                          string `json:"id"`
	SkillKey                    string `json:"skillKey"`
	Name                        string `json:"name"`
	DisplayName                 string `json:"displayName,omitempty"`
	Category                    string `json:"category,omitempty"`
	Description                 string `json:"description,omitempty"`
	Version                     string `json:"version,omitempty"`
	Status                      string `json:"status,omitempty"`
	Visibility                  string `json:"visibility,omitempty"`
	TimeoutSeconds              int64  `json:"timeoutSeconds,omitempty"`
	ApplicableAudienceScenarios string `json:"applicableAudienceScenarios,omitempty"`
	UsageFlow                   string `json:"usageFlow,omitempty"`
}

type LifecycleSkillLibraryResponse struct {
	Total int64                       `json:"total"`
	List  []LifecycleSkillLibraryItem `json:"list"`
}

type LifecycleCardStatus string

const (
	LifecycleCardStatusPending    LifecycleCardStatus = "pending"
	LifecycleCardStatusActive     LifecycleCardStatus = "active"
	LifecycleCardStatusDone       LifecycleCardStatus = "done"
	LifecycleCardStatusSkipped    LifecycleCardStatus = "skipped"
	LifecycleCardStatusTerminated LifecycleCardStatus = "terminated"
)

type LifecycleCardState struct {
	CardID             string              `json:"cardId,omitempty"`
	NodeCode           string              `json:"nodeCode,omitempty"`
	NodeID             string              `json:"nodeId,omitempty"`
	RequirementNodeID  string              `json:"requirementNodeId,omitempty"`
	Status             LifecycleCardStatus `json:"status"`
	StatusText         string              `json:"statusText,omitempty"`
	TemplateStatusText string              `json:"templateStatusText,omitempty"`
	Title              string              `json:"title,omitempty"`
	Description        string              `json:"description,omitempty"`
	Series             string              `json:"series,omitempty"`
	PhaseCode          string              `json:"phaseCode,omitempty"`
	PhaseName          string              `json:"phaseName,omitempty"`
	SortOrder          int                 `json:"sortOrder,omitempty"`
	CanSkip            bool                `json:"canSkip"`
	SkipTaskGeneration bool                `json:"skipTaskGeneration"`
	SelectedSkillID    *string             `json:"selectedSkillId"`
	RunCompleted       bool                `json:"runCompleted"`
	TraceID            string              `json:"traceId,omitempty"`
	TraceDocPath       string              `json:"traceDocPath,omitempty"`
	TraceDocsBranch    string              `json:"traceDocsBranch,omitempty"`
	TraceStatus        string              `json:"traceStatus,omitempty"`
	TraceStatusText    string              `json:"traceStatusText,omitempty"`
	AvailableSkillIDs  []string            `json:"availableSkillIds,omitempty"`
	RollbackMarkType   string              `json:"rollbackMarkType"`
	AssigneeUserID     string              `json:"assigneeUserId,omitempty"`
	PlannedStartAt     *int64              `json:"plannedStartAt,omitempty"`
	PlannedEndAt       *int64              `json:"plannedEndAt,omitempty"`
	StartedAt          *int64              `json:"startedAt,omitempty"`
	ParticipantUserIDs []string            `json:"participantUserIds,omitempty"`
}

// CardRole 卡片关联角色
type CardRole struct {
	RoleID   string `json:"roleId"`
	RoleKey  string `json:"roleKey"`
	RoleName string `json:"roleName"`
}

type LifecyclePhaseCard struct {
	CardID             string              `json:"cardId"`
	NodeCode           string              `json:"nodeCode,omitempty"`
	NodeID             string              `json:"nodeId,omitempty"`
	RequirementNodeID  string              `json:"requirementNodeId,omitempty"`
	Status             LifecycleCardStatus `json:"status"`
	StatusText         string              `json:"statusText,omitempty"`
	TemplateStatusText string              `json:"templateStatusText,omitempty"`
	Title              string              `json:"title,omitempty"`
	Description        string              `json:"description,omitempty"`
	Series             string              `json:"series,omitempty"`
	PhaseCode          string              `json:"phaseCode,omitempty"`
	PhaseName          string              `json:"phaseName,omitempty"`
	SortOrder          int                 `json:"sortOrder,omitempty"`
	CanSkip            bool                `json:"canSkip"`
	SkipTaskGeneration bool                `json:"skipTaskGeneration"`
	SelectedSkillID    *string             `json:"selectedSkillId"`
	RunCompleted       bool                `json:"runCompleted"`
	RollbackMarkType   string              `json:"rollbackMarkType"`
	Roles              []CardRole          `json:"roles,omitempty"`
	// Visible 由后端按需求实际启用的角色算出（规则见 logic/requirement_flow_visibility.go）。
	// 前端直接用它过滤即可，**不要再在前端自己算一遍**——这条规则以前只住在
	// flowVisibility.ts 里，导致 Agent/MCP 那条链路拿不到，把用户没启用的节点当成待办，
	// 回答"这条需求卡在哪"时指向了根本不存在的节点。现在规则下沉到后端，两端共用一份。
	Visible bool `json:"visible"`
}

type LifecyclePhase struct {
	ID              string               `json:"id"`
	PhaseCode       string               `json:"phaseCode"`
	PhaseName       string               `json:"phaseName"`
	PhaseOrder      int                  `json:"phaseOrder"`
	Status          string               `json:"status"`
	StatusText      string               `json:"statusText,omitempty"`
	ProgressPercent float64              `json:"progressPercent"`
	StartedAt       *int64               `json:"startedAt"`
	CompletedAt     *int64               `json:"completedAt"`
	Summary         string               `json:"summary,omitempty"`
	Cards           []LifecyclePhaseCard `json:"cards"`
}

type LifecycleRoleParticipants struct {
	PM  []string `json:"PM"`
	PD  []string `json:"PD"`
	UI  []string `json:"UI"`
	DEV []string `json:"DEV"`
	QC  []string `json:"QC"`
}

// RegionalRequirementFields accepts partial updates. An empty string clears the field.
type RegionalRequirementFields struct {
	Publicity             *string `json:"publicity,omitempty"`
	Operations            *string `json:"operations,omitempty"`
	Source                *string `json:"source,omitempty"`
	CollaborationTeam     *string `json:"collaborationTeam,omitempty"`
	PlannedCompletionDate *string `json:"plannedCompletionDate,omitempty"`
}

type RegionalFlowChange struct {
	Control string `json:"control"`
	Enabled *bool  `json:"enabled"`
}

type RegionalFlowControl struct {
	Enabled        bool   `json:"enabled"`
	DisabledReason string `json:"disabledReason,omitempty"`
}

type LifecycleRequirement struct {
	DevelopmentFlow           *LifecycleDevelopmentFlowControl `json:"developmentFlow,omitempty"`
	CurrentNodeTitle          string                           `json:"currentNodeTitle,omitempty"`
	RegionalInfo              *RegionalRequirementFields       `json:"regionalInfo,omitempty"`
	RegionalFlow              map[string]RegionalFlowControl   `json:"regionalFlow,omitempty"`
	RegionalCurrentNodeCode   string                           `json:"regionalCurrentNodeCode,omitempty"`
	InfoReviewRequirementType *string                          `json:"infoReviewRequirementType"`
	InfoReviewComplexity      *string                          `json:"infoReviewComplexity"`
	InfoReviewClientTypes     []string                         `json:"infoReviewClientTypes"`
	InfoReviewSites           []string                         `json:"infoReviewSites"`
	ReviewResult              string                           `json:"reviewResult"`

	ID                           string                             `json:"id"`
	Title                        string                             `json:"title"`
	Description                  string                             `json:"description"`
	ProjectID                    string                             `json:"projectId"`
	SpaceID                      string                             `json:"spaceId,omitempty"`
	SpaceName                    string                             `json:"spaceName,omitempty"`
	BusinessID                   string                             `json:"businessId,omitempty"`
	LeadBusinessID               string                             `json:"leadBusinessId,omitempty"`
	BusinessIDs                  []string                           `json:"businessIds,omitempty"`
	BusinessName                 string                             `json:"businessName,omitempty"`
	ParentBusinessID             *int64                             `json:"parentBusinessId"`
	ParentBusinessName           string                             `json:"parentBusinessName,omitempty"`
	ProjectName                  string                             `json:"projectName,omitempty"`
	TemplateID                   string                             `json:"templateId,omitempty"`
	TemplateName                 string                             `json:"templateName,omitempty"`
	TemplateVersion              int                                `json:"templateVersion,omitempty"`
	Priority                     string                             `json:"priority"`
	OwnerUserID                  string                             `json:"owner_user_id,omitempty"`
	CreatorID                    string                             `json:"creatorId"`
	CreatorName                  string                             `json:"creatorName"`
	CreatorAvatarURL             string                             `json:"creatorAvatarUrl,omitempty"`
	ProposerUserID               string                             `json:"proposerUserId"`
	ActualProposer               *string                            `json:"actualProposer"`
	FunctionalModule             string                             `json:"functionalModule"`
	ClientTypes                  []string                           `json:"clientTypes"`
	Complexity                   string                             `json:"complexity"`
	RequirementType              string                             `json:"requirementType"`
	ProposedAt                   *int64                             `json:"proposedAt"`
	ReleasedDate                 *string                            `json:"releasedDate,omitempty"`
	ReleasedAt                   *int64                             `json:"releasedAt,omitempty"`
	FeExpectedReleaseDate        *string                            `json:"feExpectedReleaseDate"`
	AppExpectedReleaseDate       *string                            `json:"appExpectedReleaseDate"`
	ServerExpectedReleaseDate    *string                            `json:"serverExpectedReleaseDate"`
	ExpectedGoLive               *string                            `json:"expectedGoLive"`
	StartedAt                    *int64                             `json:"startedAt,omitempty"`
	CompletedAt                  *int64                             `json:"completedAt,omitempty"`
	TerminatedAt                 *int64                             `json:"terminatedAt,omitempty"`
	Members                      []LifecycleProjectRoleGroup        `json:"members"`
	EnabledRoleKeys              []string                           `json:"enabledRoleKeys,omitempty"`
	Status                       LifecycleRequirementStatus         `json:"status"`
	CurrentPhaseCode             string                             `json:"currentPhaseCode,omitempty"`
	CurrentNodePhaseOrder        int64                              `json:"-"`
	CurrentNodeSortOrder         int64                              `json:"-"`
	Cards                        map[string]LifecycleCardState      `json:"cards"`
	CardDefinitions              []LifecycleTemplateNodeDefinition  `json:"cardDefinitions,omitempty"`
	PhaseDefinitions             []LifecycleTemplatePhaseDefinition `json:"phaseDefinitions,omitempty"`
	Phases                       []LifecyclePhase                   `json:"phases,omitempty"`
	Summary                      string                             `json:"summary"`
	StatusText                   string                             `json:"statusText,omitempty"`
	CurrentVisibleNodeStatusText string                             `json:"currentVisibleNodeStatusText,omitempty"`
	CurrentVisibleNodeId         string                             `json:"currentVisibleNodeId,omitempty"`
	CurrentVisibleNodeCode       string                             `json:"currentVisibleNodeCode,omitempty"`
	UpdatedAt                    int64                              `json:"updatedAt"`
	Version                      string                             `json:"version,omitempty"`
	CreatedAt                    int64                              `json:"createdAt,omitempty"`
	RequirementNo                string                             `json:"requirementNo,omitempty"`
	ParentRequirementId          *string                            `json:"parentRequirementId,omitempty"`
	TerminateReason              *string                            `json:"terminateReason,omitempty"`
	IterationID                  *string                            `json:"iterationId"`
	RequiresTranslation          bool                               `json:"requiresTranslation"`
	SecurityAcceptanceInfo       string                             `json:"securityAcceptanceInfo,omitempty"`
	NodeSchedules                []LifecycleRequirementNodeSchedule `json:"nodeSchedules"`
	RelatedRequirements          []RelatedRequirementItem           `json:"relatedRequirements"`
	Tags                         []Tag                              `json:"tags"`
}

type RelatedRequirementItem struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	RequirementNo string `json:"requirementNo,omitempty"`
}

type LifecycleTemplateSummary struct {
	ID          string `json:"id"`
	TemplateKey string `json:"templateKey"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     int    `json:"version"`
	Status      string `json:"status"`
	IsDefault   bool   `json:"isDefault"`
}

type LifecycleTemplateListResponse struct {
	List []LifecycleTemplateSummary `json:"list"`
}

type LifecycleTemplateOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	TemplateKey string `json:"templateKey"`
	Version     int    `json:"version"`
	IsDefault   bool   `json:"isDefault"`
}

type LifecycleTemplateOptionListResponse struct {
	RegularTemplateID string                    `json:"regularTemplateId"`
	List              []LifecycleTemplateOption `json:"list"`
}

type LifecycleTemplateNodeSkillDefinition struct {
	ID         string `json:"id"`
	SkillID    string `json:"skillId"`
	SkillKey   string `json:"skillKey,omitempty"`
	Name       string `json:"name,omitempty"`
	Visibility string `json:"visibility,omitempty"`
	SortOrder  int    `json:"sortOrder"`
	IsDefault  bool   `json:"isDefault"`
}

type LifecycleTemplateNodeDefinition struct {
	ID                 string                                 `json:"id"`
	NodeCode           string                                 `json:"nodeCode"`
	Title              string                                 `json:"title"`
	Description        string                                 `json:"description,omitempty"`
	Series             string                                 `json:"series"`
	Category           string                                 `json:"category,omitempty"`
	RoleID             string                                 `json:"roleId"`
	RoleKey            string                                 `json:"roleKey,omitempty"`
	NodeType           string                                 `json:"nodeType"`
	SortOrder          int                                    `json:"sortOrder"`
	CanSkip            bool                                   `json:"canSkip"`
	DefaultTaskRules   json.RawMessage                        `json:"defaultTaskRules"`
	SkipTaskGeneration bool                                   `json:"skipTaskGeneration"`
	PromptTemplate     string                                 `json:"promptTemplate,omitempty"`
	InputContext       any                                    `json:"inputContext,omitempty"`
	OutputSummary      any                                    `json:"outputSummary,omitempty"`
	Skills             []LifecycleTemplateNodeSkillDefinition `json:"skills,omitempty"`
	DefaultSkillID     string                                 `json:"defaultSkillId,omitempty"`
	PhaseCode          string                                 `json:"phaseCode,omitempty"`
	PhaseName          string                                 `json:"phaseName,omitempty"`
	PhaseOrder         int                                    `json:"phaseOrder,omitempty"`
	StatusText         string                                 `json:"statusText,omitempty"`
}

type LifecycleTemplatePhaseDefinition struct {
	ID          string                            `json:"id"`
	PhaseCode   string                            `json:"phaseCode"`
	PhaseName   string                            `json:"phaseName"`
	PhaseOrder  int                               `json:"phaseOrder"`
	OwnerRoleID string                            `json:"ownerRoleId,omitempty"`
	Nodes       []LifecycleTemplateNodeDefinition `json:"nodes,omitempty"`
}

type LifecycleTemplateDetail struct {
	DevelopmentFlow *LifecycleDevelopmentFlowConfig    `json:"developmentFlow,omitempty"`
	ID              string                             `json:"id"`
	TemplateKey     string                             `json:"templateKey"`
	Name            string                             `json:"name"`
	Description     string                             `json:"description,omitempty"`
	Version         int                                `json:"version"`
	Status          string                             `json:"status"`
	IsDefault       bool                               `json:"isDefault"`
	Phases          []LifecycleTemplatePhaseDefinition `json:"phases"`
}

type LifecycleDevelopmentFlowConfig struct {
	DefaultSkipped bool     `json:"defaultSkipped,omitempty"`
	Enabled        bool     `json:"enabled"`
	PhaseCodes     []string `json:"phaseCodes"`
}

type LifecycleDevelopmentFlowControl struct {
	Skipped        bool     `json:"skipped"`
	CanToggle      bool     `json:"canToggle"`
	SkippedCardIDs []string `json:"skippedCardIds,omitempty"`
	HiddenCardIDs  []string `json:"hiddenCardIds,omitempty"`
}

type LifecycleTemplateNodeSkillWriteRequest struct {
	SkillID   string `json:"skillId"`
	SortOrder int    `json:"sortOrder,omitempty"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

type LifecycleTemplateNodeWriteRequest struct {
	RoleID             string                                   `json:"roleId"`
	RoleKey            string                                   `json:"roleKey,omitempty"`
	Category           string                                   `json:"category,omitempty"`
	NodeCode           string                                   `json:"nodeCode"`
	Title              string                                   `json:"title"`
	Description        string                                   `json:"description,omitempty"`
	Series             string                                   `json:"series"`
	NodeType           string                                   `json:"nodeType,omitempty"`
	SortOrder          int                                      `json:"sortOrder"`
	CanSkip            *bool                                    `json:"canSkip,omitempty"`
	DefaultTaskRules   json.RawMessage                          `json:"defaultTaskRules,omitempty"`
	SkipTaskGeneration *bool                                    `json:"skipTaskGeneration,omitempty"`
	PromptTemplate     string                                   `json:"promptTemplate,omitempty"`
	InputContext       any                                      `json:"inputContext,omitempty"`
	OutputSummary      any                                      `json:"outputSummary,omitempty"`
	Skills             []LifecycleTemplateNodeSkillWriteRequest `json:"skills,omitempty"`
	StatusText         string                                   `json:"statusText,omitempty"`
}

type LifecycleTemplatePhaseWriteRequest struct {
	OwnerRoleID string                              `json:"ownerRoleId,omitempty"`
	PhaseCode   string                              `json:"phaseCode"`
	PhaseName   string                              `json:"phaseName"`
	PhaseOrder  int                                 `json:"phaseOrder"`
	Nodes       []LifecycleTemplateNodeWriteRequest `json:"nodes,omitempty"`
}

type LifecycleCreateRequirementTemplateRequest struct {
	DevelopmentFlow *LifecycleDevelopmentFlowConfig      `json:"developmentFlow,omitempty"`
	TemplateKey     string                               `json:"templateKey"`
	Name            string                               `json:"name"`
	Description     string                               `json:"description,omitempty"`
	Version         int                                  `json:"version,omitempty"`
	Status          string                               `json:"status,omitempty"`
	IsDefault       bool                                 `json:"isDefault,omitempty"`
	Phases          []LifecycleTemplatePhaseWriteRequest `json:"phases"`
}

type LifecyclePatchRequirementTemplateRequest struct {
	DevelopmentFlow *LifecycleDevelopmentFlowConfig       `json:"developmentFlow,omitempty"`
	TemplateKey     *string                               `json:"templateKey,omitempty"`
	Name            *string                               `json:"name,omitempty"`
	Description     *string                               `json:"description,omitempty"`
	Version         *int                                  `json:"version,omitempty"`
	Status          *string                               `json:"status,omitempty"`
	IsDefault       *bool                                 `json:"isDefault,omitempty"`
	Phases          *[]LifecycleTemplatePhaseWriteRequest `json:"phases,omitempty"`
}

type LifecycleDocumentOutput struct {
	ID                      string                `json:"id,omitempty"`
	DocumentID              string                `json:"documentId,omitempty"`
	ArtifactID              string                `json:"artifactId,omitempty"`
	TaskID                  string                `json:"taskId,omitempty"`
	Name                    string                `json:"name"`
	Body                    string                `json:"body"`
	FileName                string                `json:"fileName,omitempty"`
	Format                  string                `json:"format,omitempty"`
	MimeType                string                `json:"mimeType,omitempty"`
	SizeBytes               int64                 `json:"sizeBytes,omitempty"`
	PreviewSource           string                `json:"previewSource,omitempty"`
	WorkItemID              string                `json:"workItemId,omitempty"`
	ArtifactType            string                `json:"artifact_type,omitempty"`
	ArtifactKind            string                `json:"artifact_kind,omitempty"`
	SourceURL               string                `json:"source_url,omitempty"`
	OwnerRole               *LifecycleRoleSummary `json:"ownerRole,omitempty"`
	Producer                *LifecycleUserSummary `json:"producer,omitempty"`
	CanCurrentUserEditTitle bool                  `json:"canCurrentUserEditTitle"`
	CreatedAt               int64                 `json:"createdAt,omitempty"`
	UpdatedAt               int64                 `json:"updatedAt,omitempty"`
}

type LifecycleRequirementDocumentCard struct {
	CardID         string                    `json:"cardId"`
	Title          string                    `json:"title"`
	Series         string                    `json:"series,omitempty"`
	AssigneeUserID string                    `json:"assigneeUserId,omitempty"`
	Status         string                    `json:"status"`
	StatusText     string                    `json:"statusText,omitempty"`
	Files          []LifecycleDocumentOutput `json:"files"`
}

type LifecycleRequirementDocumentPhase struct {
	PhaseName  string                             `json:"phaseName"`
	PhaseOrder int                                `json:"phaseOrder"`
	Cards      []LifecycleRequirementDocumentCard `json:"cards"`
}

type LifecycleRequirementDocuments []LifecycleRequirementDocumentPhase

type LifecycleRoleSummary struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type LifecycleUserSummary struct {
	ID        string `json:"id"`
	UserKey   string `json:"userKey,omitempty"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type LifecycleSkillSummary struct {
	ID                          string `json:"id"`
	SkillKey                    string `json:"skillKey"`
	Name                        string `json:"name"`
	DisplayName                 string `json:"displayName,omitempty"`
	Category                    string `json:"category,omitempty"`
	Description                 string `json:"description,omitempty"`
	Version                     string `json:"version,omitempty"`
	Status                      string `json:"status,omitempty"`
	Visibility                  string `json:"visibility,omitempty"`
	InputSchema                 string `json:"inputSchema,omitempty"`
	OutputSchema                string `json:"outputSchema,omitempty"`
	DefaultPromptTemplate       string `json:"defaultPromptTemplate,omitempty"`
	TimeoutSeconds              int64  `json:"timeoutSeconds,omitempty"`
	ApplicableAudienceScenarios string `json:"applicableAudienceScenarios,omitempty"`
	UsageFlow                   string `json:"usageFlow,omitempty"`
}

type LifecycleCardPhaseSummary struct {
	ID              string  `json:"id"`
	PhaseCode       string  `json:"phaseCode"`
	PhaseName       string  `json:"phaseName"`
	PhaseOrder      int     `json:"phaseOrder"`
	Status          string  `json:"status"`
	StatusText      string  `json:"statusText,omitempty"`
	ProgressPercent float64 `json:"progressPercent"`
	Summary         string  `json:"summary,omitempty"`
}

type LifecycleCardDetail struct {
	TaskManagedCompletion bool `json:"taskManagedCompletion,omitempty"`

	DefaultTaskRules   json.RawMessage           `json:"defaultTaskRules"`
	ID                 string                    `json:"id"`
	RequirementID      string                    `json:"requirementId"`
	RequirementNo      string                    `json:"requirementNo,omitempty"`
	CardID             string                    `json:"cardId"`
	Title              string                    `json:"title"`
	Description        string                    `json:"description,omitempty"`
	Series             string                    `json:"series,omitempty"`
	NodeType           string                    `json:"nodeType"`
	Status             string                    `json:"status"`
	StatusText         string                    `json:"statusText,omitempty"`
	SortOrder          int                       `json:"sortOrder"`
	CanSkip            bool                      `json:"canSkip"`
	SkipTaskGeneration bool                      `json:"skipTaskGeneration"`
	PromptTemplate     string                    `json:"promptTemplate,omitempty"`
	InputContext       any                       `json:"inputContext,omitempty"`
	OutputSummary      any                       `json:"outputSummary,omitempty"`
	Phase              LifecycleCardPhaseSummary `json:"phase"`
	Role               *LifecycleRoleSummary     `json:"role,omitempty"`
	Assignee           *LifecycleUserSummary     `json:"assignee,omitempty"`
	Schedules          []LifecycleCardSchedule   `json:"schedules"`
	PlannedStartAt     *int64                    `json:"plannedStartAt"`
	PlannedEndAt       *int64                    `json:"plannedEndAt"`
	EstimateDays       *float64                  `json:"estimateDays"`
	Skills             []LifecycleSkillSummary   `json:"skills"`
	Documents          []LifecycleDocumentOutput `json:"documents"`
	Tasks              []LifecycleTask           `json:"tasks"`
	MemberProgress     *LifecycleMemberProgress  `json:"memberProgress,omitempty"`
	TraceID            string                    `json:"traceId,omitempty"`
	TraceDocPath       string                    `json:"traceDocPath,omitempty"`
	TraceDocsBranch    string                    `json:"traceDocsBranch,omitempty"`
	TraceStatus        string                    `json:"traceStatus,omitempty"`
	TraceStatusText    string                    `json:"traceStatusText,omitempty"`
	TraceBlockReason   string                    `json:"traceBlockReason,omitempty"`
	StartedAt          *int64                    `json:"startedAt"`
	CompletedAt        *int64                    `json:"completedAt"`
	CreatedAt          int64                     `json:"createdAt"`
	UpdatedAt          int64                     `json:"updatedAt"`
	RollbackMarkType   string                    `json:"rollbackMarkType"`
}

type LifecycleTaskManagementResponse struct {
	RequirementID  string                        `json:"requirementId"`
	Cards          []LifecycleTaskManagementCard `json:"cards"`
	HasRunningTask bool                          `json:"hasRunningTask"`
}

type LifecycleTaskManagementCard struct {
	NodeID     string                       `json:"nodeId"`
	CardID     string                       `json:"cardId"`
	Title      string                       `json:"title"`
	Series     string                       `json:"series,omitempty"`
	Status     string                       `json:"status"`
	StatusText string                       `json:"statusText"`
	PhaseName  string                       `json:"phaseName,omitempty"`
	PhaseOrder int                          `json:"phaseOrder"`
	SortOrder  int                          `json:"sortOrder"`
	Rows       []LifecycleTaskManagementRow `json:"rows"`
}

type LifecycleTaskManagementRow struct {
	ID                    string                            `json:"id"`
	CardID                string                            `json:"cardId"`
	RequirementNodeID     string                            `json:"requirementNodeId"`
	Name                  string                            `json:"name"`
	Status                string                            `json:"status"`
	StatusText            string                            `json:"statusText"`
	AssigneeUserID        string                            `json:"assigneeUserId,omitempty"`
	AssigneeUserKey       string                            `json:"assigneeUserKey,omitempty"`
	AssigneeName          string                            `json:"assigneeName"`
	AssigneeAvatarURL     string                            `json:"assigneeAvatarUrl,omitempty"`
	PlannedStartAt        *int64                            `json:"plannedStartAt"`
	PlannedEndAt          *int64                            `json:"plannedEndAt"`
	EstimateDays          *float64                          `json:"estimateDays"`
	TaskID                string                            `json:"taskId,omitempty"`
	IsLink                bool                              `json:"isLink"`
	CanExecute            bool                              `json:"canExecute"`
	ExecuteDisabledReason string                            `json:"executeDisabledReason,omitempty"`
	Documents             []LifecycleTaskManagementDocument `json:"documents"`
}

type LifecycleTaskManagementDocument struct {
	ID            string `json:"id,omitempty"`
	DocumentID    string `json:"documentId,omitempty"`
	ArtifactID    string `json:"artifactId,omitempty"`
	TaskID        string `json:"taskId,omitempty"`
	Name          string `json:"name"`
	FileName      string `json:"fileName,omitempty"`
	Format        string `json:"format,omitempty"`
	MimeType      string `json:"mimeType,omitempty"`
	PreviewSource string `json:"previewSource,omitempty"`
	UpdatedAt     int64  `json:"updatedAt,omitempty"`
}

type LifecycleMemberProgress struct {
	Mode                          string                          `json:"mode"`
	TotalAssignees                int                             `json:"totalAssignees"`
	CompletedAssignees            int                             `json:"completedAssignees"`
	ProgressText                  string                          `json:"progressText"`
	PendingMembersText            string                          `json:"pendingMembersText,omitempty"`
	CanCurrentUserExecute         bool                            `json:"canCurrentUserExecute"`
	ExecuteDisabledReason         string                          `json:"executeDisabledReason"`
	CanCurrentUserCompleteOwnPart bool                            `json:"canCurrentUserCompleteOwnPart"`
	CompleteOwnPartDisabledReason string                          `json:"completeOwnPartDisabledReason"`
	CanCurrentUserCompleteNode    bool                            `json:"canCurrentUserCompleteNode"`
	CompleteNodeDisabledReason    string                          `json:"completeNodeDisabledReason"`
	CurrentUserPartStatus         string                          `json:"currentUserPartStatus,omitempty"`
	Members                       []LifecycleMemberProgressMember `json:"members"`
	ClosedBy                      *LifecycleUserSummary           `json:"closedBy,omitempty"`
	ClosedAt                      *int64                          `json:"closedAt"`
}

type LifecycleMemberProgressMember struct {
	UserID         string   `json:"userId"`
	UserKey        string   `json:"userKey,omitempty"`
	Username       string   `json:"username"`
	AvatarURL      string   `json:"avatarUrl,omitempty"`
	RoleID         string   `json:"roleId,omitempty"`
	RoleKey        string   `json:"roleKey,omitempty"`
	RoleName       string   `json:"roleName,omitempty"`
	PartStatus     string   `json:"partStatus"`
	TaskCount      int      `json:"taskCount"`
	LastTaskID     *string  `json:"lastTaskId"`
	PlannedStartAt *int64   `json:"plannedStartAt"`
	PlannedEndAt   *int64   `json:"plannedEndAt"`
	EstimateDays   *float64 `json:"estimateDays"`
	CompletedAt    *int64   `json:"completedAt"`
	CompletedBy    *string  `json:"completedBy"`
}

type LifecycleCardSchedule struct {
	AssigneeUserID string                `json:"assigneeUserId,omitempty"`
	Assignee       *LifecycleUserSummary `json:"assignee,omitempty"`
	PlannedStartAt *int64                `json:"plannedStartAt"`
	PlannedEndAt   *int64                `json:"plannedEndAt"`
	EstimateDays   *float64              `json:"estimateDays"`
}

type LifecycleRequirementsQuery struct {
	Page                int
	PageSize            int
	Mine                bool
	AvailableForProject string
	Title               string
	ProjectID           string
	SpaceID             string
	BusinessID          string
	ProjectName         string
	ProjectDescription  string
	RequirementType     string
	Status              string
	UserID              string
	// 排序（Spec: .ray/docs/contracts/FEAT-r001-requirement-list-sorting.spec.md）
	SortField string // "priority" | "status" | "updatedAt" | ""
	SortOrder string // "asc" | "desc" | ""
	// 过滤：优先级多选 + 更新时间范围
	Priorities    []string // 空=不过滤
	UpdatedAtFrom int64    // Unix 秒，0=不限制
	UpdatedAtTo   int64    // Unix 秒，0=不限制
	// 关联需求选择器："all" 时跳过权限过滤，可搜索平台所有需求
	Scope string
}

type RecentRequirementLeadBusinessResponse struct {
	LeadBusinessID string `json:"leadBusinessId,omitempty"`
	ProjectID      string `json:"projectId,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
}

type LifecycleRequirementsSummary struct {
	Total      int `json:"total"`
	InProgress int `json:"inProgress"`
	Completed  int `json:"completed"`
	Terminated int `json:"terminated"`
}

type LifecycleRequirementsPageResponse struct {
	List     []LifecycleRequirement       `json:"list"`
	Page     int                          `json:"page"`
	PageSize int                          `json:"pageSize"`
	Total    int                          `json:"total"`
	HasMore  bool                         `json:"hasMore"`
	Summary  LifecycleRequirementsSummary `json:"summary"`
}

// WorkbenchRequirementsQuery 工作台专用需求列表查询，独立于空间/项目列表接口。
// 额外支持：currentPhaseCode 阶段筛选、priority 优先级筛选、priorityOrder 优先级排序。
type WorkbenchRequirementsQuery struct {
	Page             int
	PageSize         int
	Mine             bool
	Title            string
	ProjectID        string
	SpaceID          string
	BusinessID       string
	Status           string
	CurrentPhaseCode string
	Priority         string
	PriorityOrder    string // "asc"（P0 优先）或 "desc"（P3 优先），空值=不排序
	UserID           string
}

type LifecycleCompetitorMonitorSource struct {
	DeliveryID string `json:"deliveryId"`
	ItemID     string `json:"itemId"`
}

type LifecycleCreateRequirementRequest struct {
	CompetitorMonitorSource *LifecycleCompetitorMonitorSource       `json:"competitorMonitorSource,omitempty"`
	RegionalInfo            *RegionalRequirementFields              `json:"regionalInfo,omitempty"`
	InfoReviewSites         []string                                `json:"infoReviewSites,omitempty"`
	Title                   string                                  `json:"title"`
	Description             string                                  `json:"description"`
	ProjectID               string                                  `json:"projectId"`
	SpaceID                 string                                  `json:"spaceId,omitempty"`
	BusinessID              string                                  `json:"businessId,omitempty"`
	LeadBusinessID          string                                  `json:"leadBusinessId,omitempty"`
	BusinessIDs             []string                                `json:"businessIds,omitempty"`
	ParentBusinessID        int64                                   `json:"parentBusinessId"`
	ParentBusinessName      string                                  `json:"parentBusinessName,omitempty"`
	TemplateID              string                                  `json:"templateId"`
	Priority                string                                  `json:"priority"`
	OwnerUserID             string                                  `json:"owner_user_id,omitempty"`
	CreatorID               string                                  `json:"creatorId"`
	CreatorName             string                                  `json:"creatorName"`
	ActualProposer          *string                                 `json:"actualProposer"`
	ExpectedGoLive          *string                                 `json:"expectedGoLive"`
	Members                 []CreateLifecycleProjectMemberRoleGroup `json:"members"`
	IterationID             string                                  `json:"iterationId,omitempty"`
	RequiresTranslation     bool                                    `json:"requiresTranslation,omitempty"`
	RelatedRequirementIDs   []string                                `json:"relatedRequirementIds,omitempty"`
	FeedbackID              string                                  `json:"feedbackId,omitempty"`
}

type LifecyclePatchRequirementRequest struct {
	SkipDevelopmentFlow       *bool                      `json:"skipDevelopmentFlow,omitempty"`
	RegionalInfo              *RegionalRequirementFields `json:"regionalInfo,omitempty"`
	RegionalFlowChange        *RegionalFlowChange        `json:"regionalFlowChange,omitempty"`
	RegionalSuspended         *bool                      `json:"regionalSuspended,omitempty"`
	InfoReviewRequirementType *string                    `json:"infoReviewRequirementType,omitempty"`
	InfoReviewComplexity      *string                    `json:"infoReviewComplexity,omitempty"`
	InfoReviewClientTypes     *[]string                  `json:"infoReviewClientTypes,omitempty"`

	InfoReviewSites        *[]string                                `json:"infoReviewSites,omitempty"`
	Title                  *string                                  `json:"title,omitempty"`
	Description            *string                                  `json:"description,omitempty"`
	Summary                *string                                  `json:"summary,omitempty"`
	ProjectID              *string                                  `json:"projectId,omitempty"`
	SpaceID                *string                                  `json:"spaceId,omitempty"`
	BusinessID             *string                                  `json:"businessId,omitempty"`
	BusinessIDs            *[]string                                `json:"businessIds,omitempty"`
	ParentBusinessID       *int64                                   `json:"parentBusinessId,omitempty"`
	ParentBusinessName     *string                                  `json:"parentBusinessName,omitempty"`
	Priority               *string                                  `json:"priority,omitempty"`
	OwnerUserID            *string                                  `json:"owner_user_id,omitempty"`
	CreatorID              *string                                  `json:"creatorId,omitempty"`
	CreatorName            *string                                  `json:"creatorName,omitempty"`
	ProposerUserID         *string                                  `json:"proposerUserId,omitempty"`
	ActualProposer         NullableString                           `json:"actualProposer"`
	FunctionalModule       *string                                  `json:"functionalModule,omitempty"`
	ClientTypes            *[]string                                `json:"clientTypes,omitempty"`
	Complexity             *string                                  `json:"complexity,omitempty"`
	RequirementType        *string                                  `json:"requirementType,omitempty"`
	ProposedAt             NullableInt64                            `json:"proposedAt"`
	ExpectedGoLive         NullableString                           `json:"expectedGoLive"`
	Members                *[]CreateLifecycleProjectMemberRoleGroup `json:"members,omitempty"`
	Status                 *LifecycleRequirementStatus              `json:"status,omitempty"`
	LeadBusinessID         *string                                  `json:"leadBusinessId,omitempty"`
	IterationID            *string                                  `json:"iterationId,omitempty"`
	RelatedRequirementIDs  *[]string                                `json:"relatedRequirementIds,omitempty"`
	RequiresTranslation    *bool                                    `json:"requiresTranslation,omitempty"`
	SecurityAcceptanceInfo *string                                  `json:"securityAcceptanceInfo,omitempty"`
	// ReviewResult 侧栏编辑入口：不落 requirements 表，批量回写 REVIEW 阶段下的外审 work-items。
	ReviewResult                  NullableString `json:"reviewResult"`
	PreserveBusinessOnProjectMove bool           `json:"-"`
}

type LifecycleRequirementTypeSwitchRequest struct {
	TargetType     string `json:"targetType"`
	SourceVersion  string `json:"sourceVersion"`
	PlanVersion    string `json:"planVersion"`
	IdempotencyKey string `json:"idempotencyKey"`
	Reason         string `json:"reason,omitempty"`
}

type LifecycleRequirementTypeSwitchPreview struct {
	CurrentType         string                                 `json:"currentType"`
	TargetType          string                                 `json:"targetType"`
	Noop                bool                                   `json:"noop"`
	FromTemplate        LifecycleRequirementTypeSwitchTemplate `json:"fromTemplate"`
	ToTemplate          LifecycleRequirementTypeSwitchTemplate `json:"toTemplate"`
	CurrentNode         *LifecycleRequirementTypeSwitchNodeRef `json:"currentNode,omitempty"`
	TargetCurrentNode   *LifecycleRequirementTypeSwitchNodeRef `json:"targetCurrentNode,omitempty"`
	ReopenTargetCurrent bool                                   `json:"reopenTargetCurrent"`
	SourceVersion       string                                 `json:"sourceVersion"`
	PlanVersion         string                                 `json:"planVersion"`
	Nodes               []LifecycleRequirementTypeSwitchNode   `json:"nodes"`
	Tasks               LifecycleRequirementTypeSwitchTasks    `json:"tasks"`
	Warnings            []string                               `json:"warnings"`
}

type LifecycleRequirementTypeSwitchTemplate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type LifecycleRequirementTypeSwitchNodeRef struct {
	NodeID string `json:"nodeId,omitempty"`
	Title  string `json:"title"`
}

type LifecycleRequirementTypeSwitchNode struct {
	NodeID     string `json:"nodeId,omitempty"`
	Code       string `json:"code"`
	Title      string `json:"title"`
	FromStatus string `json:"fromStatus,omitempty"`
	ToStatus   string `json:"toStatus"`
	Action     string `json:"action"`
}

type LifecycleRequirementTypeSwitchTask struct {
	ID           string `json:"id,omitempty"`
	Title        string `json:"title"`
	Status       string `json:"status,omitempty"`
	NodeTitle    string `json:"nodeTitle"`
	RoleKey      string `json:"roleKey,omitempty"`
	AssigneeID   string `json:"assigneeId,omitempty"`
	AssigneeName string `json:"assigneeName,omitempty"`
}

type LifecycleRequirementTypeSwitchTasks struct {
	Archived []LifecycleRequirementTypeSwitchTask `json:"archived"`
	Restored []LifecycleRequirementTypeSwitchTask `json:"restored"`
	Created  []LifecycleRequirementTypeSwitchTask `json:"created"`
}

type LifecyclePatchRequirementsBulkRequest struct {
	Items []LifecyclePatchRequirementsBulkItem `json:"items"`
}

type LifecyclePatchRequirementsBulkItem struct {
	RequirementID string                                 `json:"requirementId"`
	Patch         *LifecyclePatchRequirementsBulkItemOps `json:"patch,omitempty"`
}

type LifecyclePatchRequirementsBulkItemOps struct {
	ProjectID *string `json:"projectId,omitempty"`
}

type LifecyclePatchRequirementsBulkResponse struct {
	Items []LifecycleRequirement `json:"items"`
}

type LifecyclePatchRequirementCardRequest struct {
	Status          *LifecycleCardStatus                `json:"status,omitempty"`
	SelectedSkillID *string                             `json:"selectedSkillId,omitempty"`
	RunCompleted    *bool                               `json:"runCompleted,omitempty"`
	Schedules       []LifecycleCardScheduleWriteRequest `json:"schedules,omitempty"`
	AssigneeUserID  *string                             `json:"assigneeUserId,omitempty"`
	PlannedStartAt  *LifecycleDateTimeInput             `json:"plannedStartAt,omitempty"`
	PlannedEndAt    *LifecycleDateTimeInput             `json:"plannedEndAt,omitempty"`
	EstimateDays    *float64                            `json:"estimateDays,omitempty"`
}

type LifecycleCardScheduleWriteRequest struct {
	AssigneeUserID string                  `json:"assigneeUserId"`
	PlannedStartAt *LifecycleDateTimeInput `json:"plannedStartAt,omitempty"`
	PlannedEndAt   *LifecycleDateTimeInput `json:"plannedEndAt,omitempty"`
	EstimateDays   *float64                `json:"estimateDays,omitempty"`
}

type LifecycleDateTime struct {
	Provided bool
	IsNull   bool
	Value    string // non-empty when Provided && !IsNull
}

func (v LifecycleDateTime) MarshalJSON() ([]byte, error) {
	if v.IsNull || !v.Provided {
		return []byte("null"), nil
	}
	return json.Marshal(v.Value)
}

func (v *LifecycleDateTime) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		v.Provided = true
		v.IsNull = true
		v.Value = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		v.Provided = true
		v.IsNull = false
		v.Value = strings.TrimSpace(s)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err == nil {
		v.Provided = true
		v.IsNull = false
		v.Value = number.String()
		return nil
	}
	return fmt.Errorf("datetime value must be string or unix timestamp")
}

type LifecycleDateTimeInput string

func (v *LifecycleDateTimeInput) UnmarshalJSON(data []byte) error {
	if v == nil {
		return nil
	}
	if string(data) == "null" {
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*v = LifecycleDateTimeInput(strings.TrimSpace(text))
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err == nil {
		*v = LifecycleDateTimeInput(number.String())
		return nil
	}
	return fmt.Errorf("datetime value must be string or unix timestamp")
}

func (v LifecycleDateTimeInput) String() string {
	return strings.TrimSpace(string(v))
}

func (v LifecycleDateTimeInput) Unix() (*int64, error) {
	text := v.String()
	if text == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

type LifecycleRunRequirementSkillRequest struct {
	SkillID string `json:"skillId"`
}

type LifecycleRunRequirementSkillResponse struct {
	OK          bool                 `json:"ok"`
	Requirement LifecycleRequirement `json:"requirement"`
	Task        *LifecycleTask       `json:"task,omitempty"`
}

type LifecycleCreateRequirementTaskRequest struct {
	NodeID         string   `json:"nodeId"`
	AgentIDs       []string `json:"agentIds,omitempty"`
	SkillIDs       []string `json:"skillIds,omitempty"`
	DocumentIDs    []string `json:"documentIds,omitempty"`
	MaterialIDs    []string `json:"materialIds,omitempty"`
	Prompt         string   `json:"prompt,omitempty"`
	TriggerSource  string   `json:"triggerSource,omitempty"`
	LaunchPlatform string   `json:"launchPlatform,omitempty"`
	WorkItemID     string   `json:"workItemId,omitempty"`
}

type LifecycleUpdateTaskStatusRequest struct {
	Status string `json:"status"`
}

type LifecycleCompleteOwnPartRequest struct {
	Remark string `json:"remark,omitempty"`
}

type LifecycleCompleteCardRequest struct {
	Remark string `json:"remark,omitempty"`
}

type LifecyclePatchCardDocumentRequest struct {
	Name  string `json:"name,omitempty"`
	Title string `json:"title,omitempty"`
}

type LifecycleTask struct {
	ID                string              `json:"id"`
	TaskNo            string              `json:"taskNo"`
	RequirementID     string              `json:"requirementId"`
	CardID            string              `json:"cardId,omitempty"`
	RequirementNodeID string              `json:"requirementNodeId,omitempty"`
	WorkItemID        string              `json:"workItemId,omitempty"`
	AssigneeUserID    string              `json:"assigneeUserId,omitempty"`
	SkillIDs          []string            `json:"skillIds,omitempty"`
	AgentIDs          []string            `json:"agentIds,omitempty"`
	LaunchPlatform    string              `json:"launchPlatform,omitempty"`
	TaskType          string              `json:"taskType"`
	Prompt            string              `json:"prompt,omitempty"`
	InputPayload      string              `json:"inputPayload,omitempty"`
	ResultSummary     string              `json:"resultSummary,omitempty"`
	GeneratedMaterial string              `json:"generatedMaterial,omitempty"`
	Status            string              `json:"status"`
	TriggerSource     string              `json:"triggerSource"`
	ErrorMessage      string              `json:"errorMessage,omitempty"`
	TraceID           string              `json:"traceId,omitempty"`
	TraceDocPath      string              `json:"traceDocPath,omitempty"`
	TraceDocsBranch   string              `json:"traceDocsBranch,omitempty"`
	TraceStatus       string              `json:"traceStatus,omitempty"`
	TraceStatusText   string              `json:"traceStatusText,omitempty"`
	NexusKnowledge    *TaskNexusKnowledge `json:"nexusKnowledge,omitempty"`
	NexusContext      *TaskNexusContext   `json:"nexusContext,omitempty"`
	StartedAt         *int64              `json:"startedAt"`
	FinishedAt        *int64              `json:"finishedAt"`
	CreatedAt         int64               `json:"createdAt"`
	UpdatedAt         int64               `json:"updatedAt"`
}

type MyNodesDayCount struct {
	Date  string `json:"date"` // YYYY-MM-DD (UTC)
	Count int    `json:"count"`
}

type MyNodesWeeklyResp struct {
	Days      []MyNodesDayCount `json:"days"`
	WeekTotal int               `json:"weekTotal"`
}

// MyNodeCalendarItem 工作台日历：当前用户参与的单个节点。
type MyNodeCalendarItem struct {
	RequirementID    string `json:"requirementId"`
	RequirementTitle string `json:"requirementTitle"`
	CardID           string `json:"cardId"`
	NodeTitle        string `json:"nodeTitle"`
	Status           string `json:"status"`
	StatusText       string `json:"statusText"`
	PlannedStartAt   *int64 `json:"plannedStartAt,omitempty"`
	PlannedEndAt     *int64 `json:"plannedEndAt,omitempty"`
}

type MyNodeCalendarResponse struct {
	List []MyNodeCalendarItem `json:"list"`
}

// WorkbenchMyRequirement 工作台「我的需求」：需求详情 + 当前用户参与的节点。
type WorkbenchMyRequirement struct {
	LifecycleRequirement
	MyNodes []MyNodeCalendarItem `json:"myNodes"`
}

type WorkbenchMyRequirementsResponse struct {
	List    []WorkbenchMyRequirement     `json:"list"`
	Summary LifecycleRequirementsSummary `json:"summary"`
}

// MyActivityFeedItem 工作台动态：与我相关的需求/节点变动。
type MyActivityFeedItem struct {
	ID               string `json:"id"`
	EventType        string `json:"eventType"`
	ActorUserID      string `json:"actorUserId,omitempty"`
	ActorName        string `json:"actorName"`
	IsSelf           bool   `json:"isSelf"`
	ActionText       string `json:"actionText"`
	RequirementID    string `json:"requirementId"`
	RequirementTitle string `json:"requirementTitle"`
	NodeCode         string `json:"nodeCode,omitempty"`
	NodeTitle        string `json:"nodeTitle,omitempty"`
	Status           string `json:"status,omitempty"`
	StatusText       string `json:"statusText,omitempty"`
	UpdatedAt        int64  `json:"updatedAt"`
}

type MyActivityFeedResponse struct {
	List     []MyActivityFeedItem `json:"list"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
}

// MyActivityFeedQuery 工作台动态的服务端筛选/分页参数。
type MyActivityFeedQuery struct {
	Page      int
	PageSize  int
	Scope     string // all / self / others
	EventType string // all / requirement_created / requirement_updated / node_completed / node_updated
	WithNode  bool
	Keyword   string
	Sort      string // desc / asc
}

type LifecycleRequirementNodeSchedule struct {
	RequirementNodeID string                  `json:"requirementNodeId"`
	NodeTitle         string                  `json:"nodeTitle"`
	PlannedStartAt    *string                 `json:"plannedStartAt,omitempty"`
	PlannedEndAt      *string                 `json:"plannedEndAt,omitempty"`
	Users             []LifecycleProjectOwner `json:"users"`
}

type LifecycleRequirementNodeSchedulesResponse struct {
	Items []LifecycleRequirementNodeSchedule `json:"items"`
}

// UserBusyDateResponse 用户排期繁忙日期返回。
type UserBusyDateResponse struct {
	BusyDays []string       `json:"busyDays"`
	Tasks    []UserBusyTask `json:"tasks"`
}

type UserBusyTask struct {
	WorkItemID      string `json:"workItemId"`
	Title           string `json:"title"`
	RequirementID   string `json:"requirementId"`
	RequirementName string `json:"requirementName"`
	PlannedStart    string `json:"plannedStart"`
	PlannedEnd      string `json:"plannedEnd"`
	CanView         bool   `json:"canView"`
}

type LifecycleProjectScheduleRequirement struct {
	ID             string                             `json:"id"`
	Title          string                             `json:"title"`
	PlannedStartAt *string                            `json:"plannedStartAt"`
	PlannedEndAt   *string                            `json:"plannedEndAt"`
	NodeSchedules  []LifecycleRequirementNodeSchedule `json:"nodeSchedules"`
}

type LifecycleProjectScheduleResponse struct {
	Requirements []LifecycleProjectScheduleRequirement `json:"requirements"`
}
