/**
 * @file src/api/queryPlatformApi.ts
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner jecky, totoro-wbe
 */
import type { QueryViewSettings } from './queryViewManagementApi';
import { getApiErrorCode, request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { fixLegacyPersonnelFilter } from './legacyPersonnelFilter';

function personnelPayload<T>(payload: T): T {
    const user = useCurrentUserStore.getState().user;
    return fixLegacyPersonnelFilter(payload, user?.userId, user?.username);
}

export type QueryPlatformFilterNode = {
    logic?: 'and' | 'or' | 'AND' | 'OR';
    children?: QueryPlatformFilterNode[];
    field?: string;
    operator?: string;
    value?: unknown;
    /** Display-only resource labels returned for this filter leaf. */
    dicts?: Record<string, string>;
};

export type QueryPlatformOperator = {
    operator: string;
    displayName?: string;
    predicate?: string;
};

export type QueryPlatformOptionMapping = {
    listPath: string;
    valuePath: string;
    displayNamePath: string;
    hasChild?: boolean;
    nonSelectable?: boolean;
    children?: QueryPlatformOptionMapping;
};

export type QueryPlatformValueProvider = {
    endpoint: string;
    optionMapping: QueryPlatformOptionMapping;
};

export type QueryPlatformField = {
    related?: { entity: string; fields: QueryPlatformField[] };
    valueAliases?: Record<string, string>;
    normalizationVersion?: string;
    key: string;
    label?: string;
    displayName?: string;
    dataType: string;
    operators?: QueryPlatformOperator[];
    capability?: {
        filterable?: boolean;
        sortable?: boolean;
        filterUIVisible?: boolean;
        groupable?: boolean;
        aggregatable?: boolean;
        columnable?: boolean;
        editable?: boolean;
        operators?: QueryPlatformOperator[];
    };
    columnDisplay?: {
        jsonPath: string;
        dictKey?: string;
        resolver?: unknown;
    };
    valueProvider?: QueryPlatformValueProvider;
};

export type QueryPlatformSchema = {
    entity: string;
    fieldGroups: Array<{
        dataType: string;
        displayName: string;
        description?: string;
        fields: QueryPlatformField[];
    }>;
};

export type QueryPlatformSearchRequest = {
    groupMode?: 'combination';
    groupPath?: Array<{ key: string; value: unknown }>;
    entity: string;
    filter: QueryPlatformFilterNode;
    sort?: Array<{ key: string; direction: 'asc' | 'desc' }>;
    page?: number;
    pageSize?: number;
    cursor?: string;
    spaceId?: string;
    spaceIds?: string[];
    requirementId?: string;
    feedbackId?: string;
};

export type QueryPlatformPagination = {
    page?: number;
    pageSize: number;
    total: number;
    nextCursor?: string;
    hasMore: boolean;
};

export type QueryPlatformSearchResponse = {
    entity: string;
    items: Array<Record<string, unknown>>;
    dicts?: Record<string, Record<string, string>>;
    pagination: QueryPlatformPagination;
};

type QueryPlatformLegacySearchResponse = Omit<QueryPlatformSearchResponse, 'pagination'> & {
    pagination?: QueryPlatformPagination;
    page?: number;
    pageSize?: number;
    total?: number;
    nextCursor?: string;
    hasMore?: boolean;
};

export type QueryPlatformGroupBy = {
    key: string;
};

export type QueryPlatformGroupNode = {
    key: string;
    value: unknown | null;
    count: number;
    children?: QueryPlatformGroupNode[];
};

export type QueryPlatformGroupsRequest = {
    groupMode?: 'combination';
    entity: string;
    filter: QueryPlatformFilterNode;
    groupBy: QueryPlatformGroupBy[];
    spaceId?: string;
    spaceIds?: string[];
};

export type QueryPlatformGroupsResponse = {
    groups: QueryPlatformGroupNode[];
    dicts?: Record<string, Record<string, string>>;
};

export type QueryViewUser = {
    id: string;
    userKey?: string;
    username?: string;
    avatarUrl?: string;
    department?: string;
};

export type QueryViewPermissions = {
    canEditInfo?: boolean;
    canCopy?: boolean;
    canEdit?: boolean;
    canDelete?: boolean;
    canChangeVisibility?: boolean;
};

export type QueryViewDto = {
    management?: QueryViewSettings;
    id: string;
    name: string;
    entity: string;
    enableWrite?: boolean;
    scope: 'personal' | 'space';
    visibility: 'custom' | 'all';
    spaceId?: string;
    spaceIds?: string[];
    filter?: QueryPlatformFilterNode;
    groupBy?: Array<{ key: string }>;
    sort?: Array<{ key: string; direction: 'asc' | 'desc' }>;
    columns?: string[];
    fixedLeft?: string[];
    pageSize?: number;
    readGroups?: Array<{ id: string; name: string; memberCount?: number }>;
    writeGroups?: Array<{ id: string; name: string; memberCount?: number }>;
    readUsers?: QueryViewUser[];
    writeUsers?: QueryViewUser[];
    creator?: QueryViewUser;
    permissions?: QueryViewPermissions;
    created_by?: string;
    createdAt: string | number;
    updatedAt: string | number;
    isPinned?: boolean;
    pinnedAt?: string | number;
};

export type PinnedViewDto = QueryViewDto & {
    isPinned: true;
    pinnedAt: string | number;
};

export type QueryViewWritePayload = {
    management?: QueryViewSettings;
    name: string;
    entity: string;
    scope: 'personal' | 'space';
    visibility: 'custom' | 'all';
    spaceId?: string;
    spaceIds?: string[];
    filter: QueryPlatformFilterNode;
    groupBy?: Array<{ key: string }>;
    sort?: Array<{ key: string; direction: 'asc' | 'desc' }>;
    columns?: string[];
    fixedLeft?: string[];
    pageSize: number;
    readUserIds?: string[];
    writeUserIds?: string[];
    readGroupIds?: string[];
    writeGroupIds?: string[];
};

export type QueryViewPatchPayload = Partial<QueryViewWritePayload>;

export type QueryViewQuickFilterCombineLogic = 'AND' | 'OR';

export type QueryViewQuickFilterDto = {
    id: string;
    viewId: string;
    name: string;
    combineLogic: QueryViewQuickFilterCombineLogic | string;
    filter: QueryPlatformFilterNode;
    createdBy: string;
    createdAt: number;
    updatedAt: number;
};

export type QueryViewQuickFilterWritePayload = {
    name: string;
    combineLogic?: QueryViewQuickFilterCombineLogic;
    filter: QueryPlatformFilterNode;
};

export type QueryViewQuickFilterPatchPayload = Partial<QueryViewQuickFilterWritePayload>;

type QueryViewQuickFilterListResponse = {
    items: QueryViewQuickFilterDto[];
};

type QueryViewListResponse = {
    list: QueryViewDto[];
    pinnedViews?: PinnedViewDto[];
    page: number;
    pageSize: number;
    total: number;
};

export type QueryViewListResult = {
    list: QueryViewDto[];
    pinnedViews: PinnedViewDto[];
};

export async function fetchQueryPlatformSchema(entity: string, viewGrouping = false): Promise<QueryPlatformSchema> {
    const { data } = await request.get<QueryPlatformSchema>('/api/query/schema', {
        params: { entity, ...(viewGrouping ? { viewGrouping: true } : {}) },
    });
    return data;
}

export async function fetchQueryPlatformOptions(endpoint: string): Promise<unknown> {
    const { data } = await request.get<unknown>(endpoint);
    return data;
}

export async function fetchRequirementBugStatusOptions(): Promise<Array<{ value: string; label: string }>> {
    const { data } = await request.get<{ items: Array<{ value: string; displayName: string }> }>(
        '/api/query/options?entity=requirement_bug&fieldKey=status',
    );
    return data.items.map(({ value, displayName }) => ({ value, label: displayName }));
}

export async function searchQueryPlatform(
    payload: QueryPlatformSearchRequest,
    options?: { skipErrorToast?: boolean; signal?: AbortSignal } | AbortSignal,
): Promise<QueryPlatformSearchResponse> {
    let data: QueryPlatformLegacySearchResponse;
    try {
        ({ data } = await request.post<QueryPlatformLegacySearchResponse>('/api/query/search', personnelPayload(payload), options ? { ...queryErrorToastConfig(payload.entity), ...('aborted' in options ? { signal: options } : options) } : queryErrorToastConfig(payload.entity)));
    } catch (error) {
        throw localizeQueryError(error, payload.entity);
    }
    if (data.pagination) return data as QueryPlatformSearchResponse;
    const pageSize = data.pageSize ?? payload.pageSize ?? Math.max(1, data.items.length);
    const total = data.total ?? data.items.length;
    const page = data.page ?? payload.page;
    return {
        entity: data.entity,
        items: data.items,
        dicts: data.dicts,
        pagination: {
            page,
            pageSize,
            total,
            nextCursor: data.nextCursor,
            hasMore: data.hasMore ?? (page !== undefined
                ? page * pageSize < total
                : data.items.length >= pageSize && data.items.length < total),
        },
    };
}

export async function queryGroupsPlatform(
    payload: QueryPlatformGroupsRequest,
): Promise<QueryPlatformGroupsResponse> {
    try {
        const { data } = await request.post<QueryPlatformGroupsResponse>('/api/query/groups', personnelPayload(payload), queryErrorToastConfig(payload.entity));
        return data;
    } catch (error) {
        throw localizeQueryError(error, payload.entity);
    }
}

function queryErrorToastConfig(entity: string) {
    return isSpaceScopedQueryEntity(entity) ? { skipErrorToast: true } : undefined;
}

function isSpaceScopedQueryEntity(entity: string) {
    return ['work_item', 'schedule', 'requirement_bug'].includes(entity);
}

function localizeQueryError(error: unknown, entity: string): Error | unknown {
    const code = getApiErrorCode(error);
    if (code === '403') return new Error('无权查看该空间的查询数据。');
    if (code === '404' && entity === 'requirement_bug') return new Error('关联需求不存在或已不可访问。');
    if (code === '400' && ['work_item', 'schedule'].includes(entity)) return new Error('请先选择空间后再查询。');
    return error;
}

export async function fetchQueryViewsWithPins(params: {
    entity?: string;
    spaceId: string;
}): Promise<QueryViewListResult> {
    const pageSize = 100;
    const list: QueryViewDto[] = [];
    let pinnedViews: PinnedViewDto[] = [];
    let page = 1;

    while (true) {
        const { data } = await request.get<QueryViewListResponse>('/api/query/views', {
            params: { ...params, page, pageSize, ...(page > 1 ? { omitPinned: true } : {}) },
        });
        if (page === 1) {
            pinnedViews = data.pinnedViews ?? [];
        }
        const batch = data.list ?? [];
        list.push(...batch);
        if (list.length >= data.total || batch.length < pageSize) break;
        page += 1;
    }

    return { list, pinnedViews };
}

export async function fetchQueryViews(params: {
    entity?: string;
    spaceId: string;
}): Promise<QueryViewDto[]> {
    const { list } = await fetchQueryViewsWithPins(params);
    return list;
}

export async function fetchQueryView(viewId: string): Promise<QueryViewDto> {
    const { data } = await request.get<QueryViewDto>(`/api/query/views/${viewId}`);
    return data;
}

export async function createQueryView(payload: QueryViewWritePayload): Promise<QueryViewDto> {
    const { data } = await request.post<QueryViewDto>('/api/query/views', personnelPayload(payload));
    return data;
}

export async function patchQueryView(
    viewId: string,
    payload: QueryViewPatchPayload,
    options?: { skipErrorToast?: boolean },
): Promise<QueryViewDto> {
    const { data } = await request.patch<QueryViewDto>(`/api/query/views/${viewId}`, personnelPayload(payload), options);
    return data;
}

export async function deleteQueryView(viewId: string): Promise<void> {
    await request.delete(`/api/query/views/${viewId}`);
}

export async function saveQueryViewAs(
    viewId: string,
    payload: {
        management?: QueryViewSettings;
        filter?: QueryPlatformFilterNode;
        groupBy?: Array<{ key: string }>;
        sort?: Array<{ key: string; direction: 'asc' | 'desc' }>;
        columns?: string[];
        pageSize?: number;
        name: string;
        scope: 'personal' | 'space';
        visibility: 'custom' | 'all';
        readUserIds?: string[];
        writeUserIds?: string[];
        readGroupIds?: string[];
        writeGroupIds?: string[];
    },
): Promise<QueryViewDto> {
    const { data } = await request.post<QueryViewDto>(`/api/query/views/${viewId}/save-as`, personnelPayload(payload));
    return data;
}

export async function fetchQueryViewQuickFilters(viewId: string): Promise<QueryViewQuickFilterDto[]> {
    const { data } = await request.get<QueryViewQuickFilterListResponse>(
        `/api/query/views/${viewId}/quick-filters`,
    );
    return Array.isArray(data.items) ? data.items : [];
}

export async function createQueryViewQuickFilter(
    viewId: string,
    payload: QueryViewQuickFilterWritePayload,
): Promise<QueryViewQuickFilterDto> {
    const { data } = await request.post<QueryViewQuickFilterDto>(
        `/api/query/views/${viewId}/quick-filters`,
        personnelPayload(payload),
    );
    return data;
}

export async function patchQueryViewQuickFilter(
    viewId: string,
    quickFilterId: string,
    payload: QueryViewQuickFilterPatchPayload,
): Promise<QueryViewQuickFilterDto> {
    const { data } = await request.patch<QueryViewQuickFilterDto>(
        `/api/query/views/${viewId}/quick-filters/${quickFilterId}`,
        personnelPayload(payload),
    );
    return data;
}

export async function deleteQueryViewQuickFilter(
    viewId: string,
    quickFilterId: string,
): Promise<void> {
    await request.delete(`/api/query/views/${viewId}/quick-filters/${quickFilterId}`);
}

export async function duplicateQueryViewQuickFilter(
    viewId: string,
    quickFilterId: string,
): Promise<QueryViewQuickFilterDto> {
    const { data } = await request.post<QueryViewQuickFilterDto>(
        `/api/query/views/${viewId}/quick-filters/${quickFilterId}/duplicate`,
    );
    return data;
}

export async function pinQueryView(viewId: string): Promise<void> {
    await request.post(`/api/query/views/${viewId}/pin`);
}

export async function unpinQueryView(viewId: string): Promise<void> {
    await request.delete(`/api/query/views/${viewId}/pin`);
}
