import type { QueryClient } from '@tanstack/react-query';
import type {
    QueryPlatformFilterNode,
    QueryViewQuickFilterCombineLogic,
    QueryViewQuickFilterDto,
    QueryViewQuickFilterWritePayload,
} from '@/api/queryPlatformApi';
import { normalizeEntityFilter } from '@/components/advanced-entity/advancedEntityModel';
import type {
    EntityFieldDef,
    EntityViewConfig,
    FilterGroup,
} from '@/components/advanced-entity/advancedEntityTypes';
import {
    parseQueryPlatformFilter,
    serializeQueryPlatformFilter,
} from '@/components/advanced-entity/queryPlatformFilterModel';

export const QUERY_VIEW_QUICK_FILTER_NAME_MAX_LENGTH = 20;

export const EMPTY_QUERY_VIEW_QUICK_FILTER: QueryPlatformFilterNode = {
    logic: 'AND',
    children: [],
};

export const queryViewQuickFilterQueryKey = (viewId: string) => ['query-view-quick-filters', viewId] as const;

export const queryViewDetailQueryKey = (viewId: string) => ['query-view-detail', viewId] as const;

/** 视图删除后清理详情缓存，避免对已删除 viewId 继续请求 GET /api/query/views/:id。 */
export async function clearQueryViewDetailCache(
    queryClient: QueryClient,
    viewId: string,
): Promise<void> {
    const trimmedViewId = viewId.trim();
    if (!trimmedViewId) return;
    const queryKey = queryViewDetailQueryKey(trimmedViewId);
    await queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
}

/** 视图删除后清理快捷筛选缓存，避免对已删除 viewId 继续请求 quick-filters。 */
export async function clearQueryViewQuickFilterCache(
    queryClient: QueryClient,
    viewId: string,
): Promise<void> {
    const trimmedViewId = viewId.trim();
    if (!trimmedViewId) return;
    const queryKey = queryViewQuickFilterQueryKey(trimmedViewId);
    await queryClient.cancelQueries({ queryKey });
    queryClient.removeQueries({ queryKey });
}

/** 删除视图前统一清理该 viewId 关联的 React Query 缓存。 */
export async function clearQueryViewCachesOnDelete(
    queryClient: QueryClient,
    viewId: string,
): Promise<void> {
    await Promise.all([
        clearQueryViewDetailCache(queryClient, viewId),
        clearQueryViewQuickFilterCache(queryClient, viewId),
    ]);
}

export function normalizeQueryViewQuickFilterCombineLogic(
    value: unknown,
): QueryViewQuickFilterCombineLogic {
    return typeof value === 'string' && value.trim().toUpperCase() === 'OR' ? 'OR' : 'AND';
}

export function parseQueryViewQuickFilter(
    quickFilter: Pick<QueryViewQuickFilterDto, 'filter'> | undefined,
): FilterGroup | undefined {
    return normalizeEntityFilter(parseQueryPlatformFilter(quickFilter?.filter));
}

export function composeQueryViewQuickFilterConfig(
    config: EntityViewConfig,
    quickFilter: Pick<QueryViewQuickFilterDto, 'combineLogic' | 'filter'> | undefined,
): EntityViewConfig {
    if (!quickFilter) return config;

    const parentFilter = normalizeEntityFilter(config.filter);
    const childFilter = parseQueryViewQuickFilter(quickFilter);
    if (!childFilter) return config;
    if (!parentFilter) return { ...config, filter: childFilter };

    return {
        ...config,
        filter: {
            type: 'group',
            logic: normalizeQueryViewQuickFilterCombineLogic(quickFilter.combineLogic).toLowerCase() as FilterGroup['logic'],
            children: [parentFilter, childFilter],
        },
    };
}

export function buildQueryViewQuickFilterPayload(
    name: string,
    filter: FilterGroup | undefined,
    fields: EntityFieldDef[],
    combineLogic: unknown = 'AND',
): { payload: QueryViewQuickFilterWritePayload; warnings: string[]; isValid: boolean } {
    const serialized = serializeQueryPlatformFilter(normalizeEntityFilter(filter), fields);
    return {
        payload: {
            name: name.trim(),
            combineLogic: normalizeQueryViewQuickFilterCombineLogic(combineLogic),
            filter: serialized.filter ?? EMPTY_QUERY_VIEW_QUICK_FILTER,
        },
        warnings: serialized.warnings,
        isValid: serialized.filter !== undefined,
    };
}
