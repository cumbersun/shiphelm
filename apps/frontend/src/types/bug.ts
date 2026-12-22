/**
 * BUG 管理域模型——以后端 `apps/backend/internal/types/bug_types.go` 为唯一真源。
 */

import type { WorkItemTag } from './tag';

export type BugStatus =
    | 'new'
    | 'handling'
    | 'resolved'
    | 'verifying'
    | 'closed'
    | 'reopened'
    | 'rejected'
    | 'suspended';

export type BugSeverity = 'blocker' | 'critical' | 'major' | 'minor' | 'trivial';

export type BugReproducible = 'consistent' | 'occasional';

/** 后端 `BugResolution.Reason` 字段——doc 02 §2.1/5.5 给出 4 个值，未做强校验。 */
export type BugResolutionReason = 'fixed' | 'wontfix' | 'duplicate' | 'by_design';

export interface BugResolution {
    reason?: BugResolutionReason | string;
    fixDurationHours?: number;
    version?: string;
    note?: string;
}

export interface BugWatcher {
    id: string;
    name: string;
    avatarUrl?: string;
}

export interface AssigneeInfo {
    userId: string;
    userName: string;
    avatarUrl?: string;
}

export interface BugAttachment {
    id: string;
    entityType: string;
    entityId: string;
    fileUrl: string;
    fileName?: string;
    createdAt: string;
}

// ===== 展示文案表 =====

export const BUG_STATUS_LABEL: Record<BugStatus, string> = {
    new: '新建',
    handling: '处理中',
    resolved: '已解决',
    verifying: '验证中',
    closed: '已关闭',
    reopened: '重新打开',
    rejected: '已拒绝',
    suspended: '已挂起',
};

/** Figma 2577:282064 — map stored status codes or already-localized labels to the design copy. */
export function resolveBugStatusLabel(value?: string | null): string {
    const text = value?.trim() ?? '';
    if (!text) return '';
    const byCode = BUG_STATUS_LABEL[text.toLowerCase() as BugStatus];
    if (byCode) return byCode;
    const byLabel = Object.values(BUG_STATUS_LABEL).find((label) => label === text || label === `已${text}` || label.replace(/^已/, '') === text);
    return byLabel ?? text;
}

export const BUG_SEVERITY_LABEL: Record<BugSeverity, string> = {
    blocker: '阻塞',
    critical: '严重',
    major: '主要',
    minor: '次要',
    trivial: '轻微',
};

export const BUG_REPRODUCIBLE_LABEL: Record<BugReproducible, string> = {
    consistent: '必现',
    occasional: '偶现',
};

export const BUG_RESOLUTION_REASON_LABEL: Record<BugResolutionReason, string> = {
    fixed: '已修复',
    wontfix: '不予修复',
    duplicate: '重复',
    by_design: '按设计如此',
};

/** doc 2.6 状态流转矩阵的镜像，前端做客户端预校验时使用。 */
export const BUG_STATUS_TRANSITIONS: Record<BugStatus, BugStatus[]> = {
    new: ['handling', 'resolved', 'suspended'],
    handling: ['resolved', 'suspended'],
    resolved: ['closed', 'reopened', 'suspended'],
    verifying: ['closed', 'handling', 'rejected'],
    closed: ['reopened'],
    reopened: ['resolved', 'suspended'],
    rejected: [],
    suspended: ['handling', 'resolved'],
};

export function getBugStatusTransitionOptions(status: BugStatus): Array<{ value: BugStatus; label: string }> {
    return (BUG_STATUS_TRANSITIONS[status] ?? []).map((value) => ({
        value,
        label: BUG_STATUS_LABEL[value] ?? value,
    }));
}

// ===== 四个分类字段的官方枚举（doc Bug管理方案.md §1.2） =====

// BUG 分类字段（bugType / clientType / discoveryMethod / discoveryPhase / autoSource / resolveResult）
// 由后端 GET /api/enums?entityType=bug 提供 item_key + cnValue + enValue；
// 前端通过 useBugEnumsQuery() 获取，不再硬编码。提交时 value 用 item_key（英文），展示 label 用 cnValue。

/** /api/bugs 列表项（后端 BugListItemData） */
export interface BugListItem {
    id: string;
    bugNo: string;
    title: string;
    severity: BugSeverity;
    bugType: string;
    clientType: string[];
    status: BugStatus;
    assignees?: AssigneeInfo[];
    createdById?: string;
    createdByName?: string;
    createdByAvatarUrl?: string;
    primaryBusinessName?: string;
    requirementId?: string;
    requirementNo?: string;
    iterationId?: string | null;
    projectName?: string;
    note?: string;
    createdAt: string;
    updatedAt: string;
    tags?: WorkItemTag[];
}

/** /api/bugs/:id 详情（后端 BugData） */
export interface BugDetail extends BugListItem {
    description: string;
    discoveryMethod: string;
    discoveryPhase: string;
    reproducible: string;
    autoSource: string;
    expectedResult: string;
    actualResult: string;
    resolution?: BugResolution;
    projectId: string;
    primaryBusinessId: string;
    collaborationBusinessIds: string[];
    collaborationBusinessNames: string[];
    requirementId?: string;
    requirementTitle?: string;
    workItemIds?: string[];
    watchers?: Array<string | BugWatcher>;
    attachments?: BugAttachment[];
    discovererId?: string;
    discovererName?: string;
    discovererAvatarUrl?: string;
    assigneeUserIds?: string[];
    fixerId?: string;
    fixerName?: string;
    fixerAvatarUrl?: string;
    /** 线上问题复盘；后端解析失败或未填时缺省 */
    retrospective?: BugRetrospective | null;
    /** 复盘「代码CR人」的展示信息，与 retrospective.codeReviewerIds 对应 */
    codeReviewers?: AssigneeInfo[];
}

/** bugs.retrospective（JSONB，可空）。缺陷根因走 note，解决结果走 resolution.reason。 */
export interface BugRetrospective {
    missedReport?: boolean | null;
    missedTest?: boolean | null;
    notMissedTestReason?: string;
    impactScope?: string;
    codeImages?: string;
    codeReviewerIds?: string[];
    occurrence?: string;
    solution?: string;
    improvement?: string;
}

/** PATCH 用的逐字段 patch：缺省不动、null 清空。 */
export type BugRetrospectivePatch = {
    [K in keyof BugRetrospective]?: BugRetrospective[K] | null;
};

export interface BugSummary {
    total: number;
    unresolved: number;
    critical: number;
    closed: number;
    myCompleted: number;
}

export interface BugsPageData {
    list: BugListItem[];
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
}

export type BugQuickFilter = 'all' | 'unresolved' | 'critical' | 'closed';

/** 后端 sortBy 允许：bug_seq / created_at / updated_at / severity / status / title（见 bugs_model.go） */
export type BugSortField = 'updatedAt' | 'createdAt' | 'severity' | 'status' | 'bugNo';

export type BugGroupField = 'none' | 'projectName' | 'severity' | 'status' | 'primaryBusinessName';

/** 透传给 /api/bugs 与 /api/bugs/summary 的筛选条件（与后端 BugsQuery 对齐） */
export interface BugsQueryFilters {
    projectId?: string;
    spaceId?: string;
    requirementId?: string;
    status?: string;
    noInStatus?: string;
    severity?: string;
    bugType?: string;
    clientType?: string[];
    discoveryMethod?: string;
    discoveryPhase?: string;
    primaryBusinessId?: string;
    assigneeId?: string;
    discovererId?: string;
    keyword?: string;
    note?: string;
    mine?: boolean;
    updatedAtFrom?: number;
    updatedAtTo?: number;
}

export interface BugsListQuery extends BugsQueryFilters {
    page?: number;
    pageSize?: number;
    sortBy?: BugSortField;
    sortOrder?: 'asc' | 'desc';
}

/** 创建 BUG（与后端 CreateBugReq 对齐） */
export interface CreateBugInput {
    title: string;
    description: string;
    severity: BugSeverity;
    bugType: string;
    clientType: string[];
    discoveryMethod: string;
    discoveryPhase: string;
    /** 后端将去除必填限制；前端 Modal 已移除项目选择 */
    projectId?: string;
    /** 所属空间。业务线留空时，后端靠它确定 Bug 归属；不传会被拒绝创建。 */
    spaceId?: string;
    /** 选填（F11）：留空时界面显示为「无」，补选后才能推进流程。 */
    primaryBusinessId?: string;
    /** 协作业务线（feature/20260828_space_business），本次合并原样保留。 */
    collaborationBusinessIds?: string[];
    requirementId?: string;
    iterationId?: string;
    discovererId?: string;
    assigneeUserIds?: string[];
    watchers?: string[];
    reproducible: BugReproducible;
    autoSource?: string;
}
