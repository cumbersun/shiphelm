import type { QueryPlatformSearchRequest } from '@/api/queryPlatformApi';

export type RequirementBugMineFilter = 'created' | 'assigned' | undefined;
export type RequirementBugSort = 'updatedAt:desc' | 'createdAt:desc' | 'severity:desc' | 'bugNo:desc';

export interface RequirementBugFilters {
    keyword: string;
    statuses: string[];
    severities: string[];
    mine: RequirementBugMineFilter;
    sort?: RequirementBugSort;
    excludedStatuses?: string[];
}

export function buildRequirementBugSearchRequest(
    requirementId: string,
    filters: RequirementBugFilters,
): QueryPlatformSearchRequest {
    const children: NonNullable<QueryPlatformSearchRequest['filter']['children']> = [];
    const keyword = filters.keyword.trim();
    if (keyword) children.push({
        logic: 'or',
        children: [
            { field: 'title', operator: 'contains', value: keyword },
            { field: 'bug_no', operator: 'contains', value: keyword },
        ],
    });
    if (filters.excludedStatuses?.length) children.push({ field: 'status', operator: 'all_not_in', value: filters.excludedStatuses });
    if (filters.statuses.length) children.push({ field: 'status', operator: 'in', value: filters.statuses });
    if (filters.severities.length) children.push({ field: 'severity', operator: 'in', value: filters.severities });
    if (filters.mine === 'created') children.push({ field: 'mine_created', operator: 'eq', value: true });
    if (filters.mine === 'assigned') children.push({ field: 'mine_assigned', operator: 'eq', value: true });

    return {
        entity: 'requirement_bug',
        requirementId,
        filter: { logic: 'and', children },
        sort: [{
            key: filters.sort === 'bugNo:desc' ? 'bug_seq' : filters.sort === 'createdAt:desc' ? 'created_at' : filters.sort === 'severity:desc' ? 'severity' : 'updated_at',
            direction: 'desc',
        }],
        page: 1,
        pageSize: 200,
    };
}
