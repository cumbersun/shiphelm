import type { DefaultTaskRule } from '@/api/requirementTemplateApi';
/**
 * Trace：.ray/docs/traces/FEAT-aff9-requirement-lifecycle.md
 * Spec：.ray/docs/contracts/FEAT-aff9-requirement-lifecycle.spec.md
 *
 * 说明：本文件为「创建需求」「需求生命周期管理」共用域模型，与项目名 AICP 区分。
 */

import type { RequirementArtifactType } from './requirementArtifact';
import type { WorkItemTag } from './tag';

export type Priority = 'P0' | 'P1' | 'P2' | 'P3';

export type CardSeries = 'P' | 'D' | 'U' | 'V' | 'T' | 'M' | 'O';

/** 卡片业务状态（与 UI 待启动/进行中/已完成/已跳过/已终止对应） */
export type CardLifecycleStatus = 'pending' | 'active' | 'done' | 'skipped' | 'terminated';

/** 需求级状态（completed 表示已点「需求完成」） */
export type RequirementWorkflowStatus = 'in_progress' | 'completed' | 'terminated' | 'suspended';

export interface RegionalRequirementInfo {
    publicity?: string;
    operations?: string;
    source?: string;
    collaborationTeam?: string;
    plannedCompletionDate?: string;
}

export type RegionalFlowControlKey = 'assessment' | 'localReview' | 'development' | 'preRelease' | 'localAcceptance';
export type RegionalFlowState = Partial<Record<RegionalFlowControlKey, { enabled: boolean; disabledReason?: string }>>;

export interface WorkflowCardRole {
    roleId?: string;
    roleKey?: string;
    roleName?: string;
}

export interface WorkflowCardState {
    defaultTaskRules?: DefaultTaskRule[] | null;
    id?: string;
    cardId?: string;
    nodeId?: string;
    nodeCode?: string;
    requirementNodeId?: string;
    status: CardLifecycleStatus;
    statusText?: string;
    title: string;
    series: CardSeries;
    phaseCode?: string;
    phaseName?: string;
    phaseOrder?: number;
    canSkip?: boolean;
    skipTaskGeneration?: boolean;
    runCompleted?: boolean;
    selectedSkillId?: string | null;
    sortOrder?: number;
    /**
     * 回滚标记类型（由后端持久化）：
     *   'DEPENDENCY_CHANGED' — 上游卡片回滚导致本卡片依赖变更，需重新评估
     *   '' / undefined — 正常状态
     */
    rollbackMarkType?: string;
    assigneeUserId?: string;
    plannedStartAt?: number | null;
    plannedEndAt?: number | null;
    startedAt?: number | null;
    participantUserIds?: string[];
    roleKey?: string;
    roles?: WorkflowCardRole[];
    /** Frontend-only projection for system review work items rendered in the flow. */
    isReview?: boolean;
    reviewType?: RequirementReviewType;
    /** Frontend-only hint for unfinished tasks created after this node completed. */
    hasPostCompletionTasks?: boolean;
}

export interface RoleParticipants {
    PM: string[];
    PD: string[];
    UI: string[];
    DEV: string[];
    QC: string[];
    [roleKey: string]: string[];
}

export interface RequirementMemberUser {
    id?: string;
    userId: string;
    userKey?: string;
    username?: string;
    avatarUrl?: string;
    department?: string;
    isPrimary?: boolean;
    joinedAt?: number;
}

export type RequirementMemberType = 'OWNER' | 'PARTICIPANT' | 'WATCHER';

export interface RequirementMemberRole {
    roleId?: string;
    roleKey: string;
    roleName?: string;
    memberType?: RequirementMemberType;
    users: RequirementMemberUser[];
}

export interface RelatedRequirementItem {
    id: string;
    title: string;
    requirementNo?: string;
}

export interface RequirementDevelopmentFlow {
    skipped: boolean;
    canToggle: boolean;
    skippedCardIds?: string[];
    hiddenCardIds?: string[];
}

export interface Requirement {
    developmentFlow?: RequirementDevelopmentFlow;
    id: string;
    title: string;
    summary?: string;
    description: string;
    projectId: string;
    projectName?: string;
    spaceId?: string;
    spaceName?: string;
    templateId?: string;
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
    businessName?: string;
    iterationId?: string | null;
    iterationName?: string | null;
    iterationType?: string | null;
    parentRequirementId?: string;
    parentBusinessId?: string | null;
    parentBusinessName?: string | null;
    owner_user_id?: string;
    needsTranslation?: boolean;
    priority: Priority;
    creatorId: string;
    creatorName?: string;
    creatorAvatarUrl?: string;
    proposerUserId?: string;
    actualProposer: string | null;
    proposedAt?: number | null;
    functionalModule?: string | null;
    clientTypes?: string[];
    complexity?: string | null;
    /** 信息核对的需求分类，与普通/紧急需求类型分别存储。 */
    requirementType?: string | null;
    expectedGoLive: string | number | null;
    /** 是否涉及翻译；历史数据由服务端按 false 返回。 */
    requiresTranslation?: boolean;
    securityAcceptanceInfo?: string;
    /** 信息审查已确认的属性；旧服务端可能尚未返回这些字段。 */
    infoReviewRequirementType?: string | null;
    infoReviewComplexity?: string | null;
    infoReviewClientTypes?: string[];
    infoReviewSites?: string[];
    /** 服务端汇总的需求评审结果；旧服务端可能不返回；跳过或无外审节点返回 unreviewed。 */
    reviewResult?: 'unreviewed' | 'passed' | 'failed';
    feExpectedReleaseDate?: string | null;
    appExpectedReleaseDate?: string | null;
    serverExpectedReleaseDate?: string | null;
    startedAt?: number | null;
    terminatedAt?: number | null;
    members?: RequirementMemberRole[];
    participants: RoleParticipants;
    enabledRoleKeys?: string[];
    status: RequirementWorkflowStatus;
    statusText?: string;
    /** 后端投影的当前可见节点（与 current_visible_node_id 对应）。切换需求类型/状态后会刷新。 */
    currentVisibleNodeId?: string;
    /** current_visible_node_id 对应的 nodeCode；与 cards 的 key 一致，用于前端选中态回退。 */
    currentVisibleNodeCode?: string;
    cards: Record<string, WorkflowCardState>;
    phases?: Array<{
        id?: string;
        phaseName: string;
        phaseOrder: number;
        phaseCode: string;
        cards?: Array<WorkflowCardState & {
            id?: string;
            cardId?: string;
            nodeId?: string;
            nodeCode?: string;
            requirementNodeId?: string;
        }>;
    }>;
    templateName?: string;
    regionalInfo?: RegionalRequirementInfo;
    regionalFlow?: RegionalFlowState;
    regionalCurrentNodeCode?: string;
    updatedAt: number | string;
    createdAt?: number | string;
    requirementNo?: string;
    relatedRequirements?: RelatedRequirementItem[];
    tags?: WorkItemTag[];
}

// ---- Card Detail API types ----

export interface CardDetailPhase {
    id: string;
    phaseCode: string;
    phaseName: string;
    phaseOrder: number;
    status: string;
    statusText: string;
    progressPercent: number;
    summary: string;
}

export interface CardDetailRole {
    id: string;
    key: string;
    name: string;
}

export interface CardDetailAssignee {
    id: string;
    userKey: string;
    username: string;
    avatarUrl?: string;
}

export interface CardDetailSkill {
    id: string;
    skillKey: string;
    name: string;
    displayName: string;
    description?: string;
    usageFlow?: string;
    applicableAudienceScenarios?: string;
}

export interface CardDetailDocument {
    id?: string;
    documentId?: string;
    artifactId?: string;
    taskId?: string;
    name: string;
    fileName?: string;
    body: string;
    format?: string;
    mimeType?: string;
    mime_type?: string;
    sizeBytes?: number;
    previewSource?: 'task-result' | 'document';
    /** 关联 work item id（八期方案：执行页改造） */
    workItemId?: string;
    /** 产物类型：WORK_ITEM_INPUT 任务输入 / DRAFT 草稿 / FINAL 最终稿 */
    artifact_type?: RequirementArtifactType | string;
    artifact_kind?: string;
    update_at?: string | number | null;
    updated_at?: string | number | null;
    updatedAt?: string | number | null;
    ownerRole?: CardDetailRole | null;
    producer?: CardDetailAssignee | null;
    canCurrentUserEditTitle?: boolean;
    canCurrentUserEditContent?: boolean;
    /** LINK 产物的跳转地址 */
    source_url?: string;
}

export interface RequirementDocumentFile {
    id?: string;
    documentId?: string;
    artifactId?: string;
    taskId?: string;
    name: string;
    fileName?: string;
    body: string;
    format?: string;
    mimeType?: string;
    mime_type?: string;
    sizeBytes?: number;
    previewSource?: 'task-result' | 'document';
    workItemId?: string;
    artifact_type?: RequirementArtifactType | string;
    update_at?: string | number | null;
    updated_at?: string | number | null;
    updatedAt?: string | number | null;
    ownerRole?: CardDetailRole | null;
    producer?: CardDetailAssignee | null;
    canCurrentUserEditTitle?: boolean;
    canCurrentUserEditContent?: boolean;
    /** LINK 产物的跳转地址 */
    source_url?: string;
}

export interface RequirementDocumentCard {
    cardId: string;
    title: string;
    series: string;
    assigneeUserId?: string;
    status: CardLifecycleStatus;
    statusText: string;
    files: RequirementDocumentFile[];
}

export interface RequirementDocumentPhase {
    phaseName: string;
    phaseOrder: number;
    cards: RequirementDocumentCard[];
}

export interface RequirementTaskManagementDocument {
    id?: string;
    documentId?: string;
    artifactId?: string;
    taskId?: string;
    name: string;
    fileName?: string;
    format?: string;
    mimeType?: string;
    previewSource?: string;
    updatedAt?: number;
}

export interface RequirementTaskManagementRow {
    id: string;
    cardId: string;
    requirementNodeId: string;
    name: string;
    status: 'pending' | 'running' | 'completed' | string;
    statusText: string;
    assigneeUserId?: string;
    assigneeUserKey?: string;
    assigneeName: string;
    plannedStartAt: number | null;
    plannedEndAt: number | null;
    estimateDays: number | null;
    taskId?: string;
    isLink: boolean;
    canExecute: boolean;
    executeDisabledReason?: string;
    documents?: RequirementTaskManagementDocument[] | null;
}

export interface RequirementTaskManagementCard {
    nodeId: string;
    cardId: string;
    title: string;
    series?: string;
    status: CardLifecycleStatus | string;
    statusText: string;
    phaseName?: string;
    phaseOrder: number;
    sortOrder: number;
    rows: RequirementTaskManagementRow[];
}

export interface RequirementTaskManagementResponse {
    requirementId: string;
    cards: RequirementTaskManagementCard[];
    hasRunningTask: boolean;
}

export type WorkItemStatus = 'pending' | 'in_progress' | 'completed' | 'skipped' | string;

export type RequirementReviewType =
    | 'REQUIREMENT_INFO_REVIEW'
    | 'REQUIREMENT_QUALITY_REVIEW'
    | string;

export interface WorkItemReview {
    reviewType: RequirementReviewType;
    systemManaged: boolean;
    displayInFlow: boolean;
    flowPosition: string;
    blocksNextNode: boolean;
}

export interface WorkItemBlockedBy {
    nodeId: string;
    nodeName: string;
    status: string;
}

export interface WorkItemArtifact {
    id?: string;
    documentId?: string;
    artifactId?: string;
    taskId?: string;
    title?: string;
    name?: string;
    fileName?: string;
    body?: string;
    format?: string;
    mimeType?: string;
    mime_type?: string;
    sizeBytes?: number;
    status?: string;
    isLatest?: boolean;
    previewSource?: string;
    source_url?: string;
    version?: string | number;
    versionNumber?: number;
    producer?: CardDetailAssignee | null;
    createdAt?: string | number | null;
    updatedAt?: string | number | null;
}

export type WorkItemReleaseTag = 'FE' | 'APP' | 'SERVER';

export interface WorkItem {
    developmentFollowup?: boolean;
    releaseTag?: WorkItemReleaseTag | null;
    taskKind?: 'delivery' | 'operation' | null;
    taskSubType?: 'default' | 'review' | 'release' | null;
    reviewResult?: 'passed' | 'failed' | null;
    sourceTaskRuleKey?: string | null;
    id: string;
    requirementId: string;
    requirementTitle?: string;
    requirementNodeId: string;
    sourceWorkItemId?: string;
    nodeTitle: string;
    nodeCode?: string;
    workItemType: string;
    title: string;
    description?: string;
    /** 工作项自身优先级（T39：后端自 extra.agent_fields 透出；历史工作项无此值 → undefined，UI 显示「—」） */
    priority?: string;
    assigneeUserId?: string;
    assigneeUserKey?: string;
    assigneeName: string;
    assigneeAvatarUrl?: string;
    roleKey?: string;
    status: WorkItemStatus;
    plannedStartAt?: string | number | null;
    plannedEndAt?: string | number | null;
    estimateDays?: string | number | null;
    startedAt?: string | number | null;
    completedAt?: string | number | null;
    createdAt?: string | number | null;
    updatedAt?: string | number | null;
    review?: WorkItemReview;
    extra?: Record<string, unknown>;
    readiness?: 'completed' | 'skipped' | 'in_progress' | 'ready' | 'not_ready' | string;
    blockedBy?: WorkItemBlockedBy[];
    artifacts?: WorkItemArtifact[];
    finalArtifacts?: WorkItemArtifact[];
    canExecute?: boolean;
    executeDisabledReason?: string;
}

export interface WorkItemsListResponse {
    items: WorkItem[];
    total: number;
    offset: number;
    limit: number;
}

export interface CreateWorkItemPayload {
    review_result?: 'passed' | 'failed' | null;
    release_tag?: WorkItemReleaseTag | null;
    requirement_id: string;
    requirement_node_id: string;
    work_item_type: string;
    title: string;
    assignee_user_id: string;
    planned_start_at?: string | null;
    planned_end_at?: string | null;
    estimate_days?: number | string | null;
    extra?: Record<string, unknown>;
}

export interface PatchWorkItemPayload {
    review_result?: 'passed' | 'failed' | null;
    release_tag?: WorkItemReleaseTag | null;
    estimate_days?: number | null;
    planned_start_at?: string | null;
    planned_end_at?: string | null;
    assignee_user_id?: string | null;
    title?: string;
    description?: string;
    /** 'in_progress' / 'completed' / 'skipped' 等；后端 in_progress 时自动写 started_at, completed 时自动写 completed_at */
    status?: 'pending' | 'in_progress' | 'completed' | 'skipped' | string;
    security_acceptance_required?: boolean;
    security_acceptance_info?: string;
    /** research_1 完成时用户确认的质量审查物料 artifactId */
    quality_review_artifact_id?: string;
}

export interface CardDetailTask {
    id: string;
    name?: string;
    taskNo: string;
    requirementId: string;
    cardId: string;
    requirementNodeId: string;
    skillId: string;
    skillIds?: string[];
    /** 启动该任务时选用的本地编码工具标识（与 launchGatewayTask 的 platform 一致） */
    launchPlatform?: string;
    taskType: string;
    prompt?: string;
    inputPayload?: string;
    status: string;
    triggerSource: string;
    assigneeUserId?: string;
    /** 关联 work-item id（八期方案）；同节点多 work-item 时用来把 task 归属到具体 work-item */
    workItemId?: string;
    memberProgress?: CardMemberProgress;
    startedAt: number | null;
    finishedAt: number | null;
    createdAt: number;
    updatedAt: number;
}

export interface CardScheduleItem {
    assigneeUserId: string;
    assignee: CardDetailAssignee;
    plannedStartAt: number | null;
    plannedEndAt: number | null;
    estimateDays: number | null;
}

export interface CardScheduleItemInput {
    assigneeUserId: string;
    plannedStartAt?: number | null;
    plannedEndAt?: number | null;
    estimateDays?: number;
}

export type MemberPartStatus = 'pending' | 'running' | 'completed';

export interface CardMemberProgressMember {
    userId: string;
    userKey?: string;
    username: string;
    roleId?: string;
    roleKey?: string;
    roleName?: string;
    partStatus: MemberPartStatus | string;
    taskCount: number;
    lastTaskId?: string | null;
    plannedStartAt?: number | null;
    plannedEndAt?: number | null;
    estimateDays?: number | null;
    completedAt?: number | null;
    completedBy?: CardDetailAssignee | null;
}

export interface CardMemberProgress {
    mode: 'member_progress' | string;
    totalAssignees: number;
    completedAssignees: number;
    progressText: string;
    pendingMembersText: string;
    canCurrentUserExecute?: boolean;
    executeDisabledReason?: string;
    canCurrentUserCompleteOwnPart?: boolean;
    completeOwnPartDisabledReason?: string;
    canCurrentUserCompleteNode?: boolean;
    completeNodeDisabledReason?: string;
    currentUserPartStatus?: MemberPartStatus | string;
    members: CardMemberProgressMember[];
    closedBy?: CardDetailAssignee | null;
    closedAt?: number | null;
}

export interface CardDetail {
    taskManagedCompletion?: boolean;
    defaultTaskRules?: DefaultTaskRule[] | null;
    id: string;
    requirementId: string;
    requirementNo: string;
    cardId: string;
    title: string;
    description: string;
    series: CardSeries;
    nodeType: string;
    status: CardLifecycleStatus;
    statusText: string;
    sortOrder: number;
    canSkip: boolean;
    promptTemplate: string;
    inputContext: Record<string, unknown>;
    outputSummary: Record<string, unknown>;
    phase: CardDetailPhase | null;
    role: CardDetailRole | null;
    assignee: CardDetailAssignee | null;
    skills: CardDetailSkill[];
    documents: CardDetailDocument[];
    tasks: CardDetailTask[];
    memberProgress?: CardMemberProgress;
    startedAt: number | null;
    completedAt: number | null;
    createdAt: number;
    updatedAt: number;
    schedules?: CardScheduleItem[];
    plannedStartAt?: number | null;
    plannedEndAt?: number | null;
    estimateDays?: number | null;
}

/** 卡片静态定义（与原型 HTML 一致） */
export interface CardDefinition {
    defaultTaskRules?: DefaultTaskRule[] | null;
    id: string;
    cardId?: string;
    nodeId?: string;
    nodeCode?: string;
    requirementNodeId?: string;
    series: CardSeries;
    title: string;
    phaseIndex: number;
    phaseTitle: string;
    sortOrder?: number;
    canSkip?: boolean;
    skipTaskGeneration?: boolean;
    roleKey?: string;
    roles?: WorkflowCardRole[];
}
