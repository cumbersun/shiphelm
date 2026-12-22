import type { Requirement } from '@/types/requirementWorkflow';

/** 列表筛选项（不含分页） */
export interface RequirementListFilters {
    mine?: boolean;
    title?: string;
    projectName?: string;
    projectId?: string;
    availableForProject?: string;
    spaceId?: string;
    status?: string;
}

export type RequirementListSortField = 'priority' | 'status' | 'updatedAt';
export type RequirementListSortOrder = 'asc' | 'desc';

/** 与后端对齐的分页查询 */
export interface RequirementsPageQuery extends RequirementListFilters {
    page: number;
    pageSize: number;
    sortField?: RequirementListSortField;
    sortOrder?: RequirementListSortOrder;
    /** 关联需求选择器："all" 时跳过权限过滤，搜索平台所有需求 */
    scope?: string;
}

/** 当前筛选条件下的汇总（全量，非当前页） */
export interface RequirementsListSummary {
    total: number;
    inProgress: number;
    completed: number;
    terminated: number;
}

/** GET /api/requirements 分页响应 */
export interface RequirementsPageResponse {
    list: Requirement[];
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
    summary: RequirementsListSummary;
}
