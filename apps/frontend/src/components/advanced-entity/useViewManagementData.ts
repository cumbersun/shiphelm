/**
 * @file src/components/advanced-entity/useViewManagementData.ts
 * @module query-views
 * @description 列表数据与归档目录的查询，刷新保留已有数据与分页。
 * @owner hankin
 */
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { fetchViewManagementCatalog } from '@/api/queryViewManagementApi';
import { invalidateViewManagement } from './viewManagementCache';
import type { EntityViewContext, EntityViewStore } from './advancedEntityTypes';
export function viewCatalogKey(spaceId?: string | null, userId?: string) { return ['view-management-catalog', spaceId ?? '', userId ?? ''] as const; }
export function useViewCatalog(context: EntityViewContext, enabled = true) {
    return useQuery({ queryKey: viewCatalogKey(context.spaceId, context.currentUserId), queryFn: () => fetchViewManagementCatalog(context.spaceId!), enabled: enabled && Boolean(context.spaceId), refetchOnWindowFocus: false });
}
export function useViewManagementData(store: EntityViewStore, context: EntityViewContext, refreshToken: number) {
    const client = useQueryClient();
    const catalog = useViewCatalog(context);
    const views = useQuery({
        queryKey: ['view-management-list', context.spaceId ?? '', context.currentUserId ?? '', refreshToken],
        queryFn: async () => store.fetchWithPins ? store.fetchWithPins(context) : { views: await store.fetch(context), pinnedViews: [] },
        enabled: Boolean(context.spaceId), refetchOnWindowFocus: false,
    });
    const refresh = async () => {
        const results = await Promise.all([views.refetch(), catalog.refetch()]);
        if (results.some((r) => r.isError)) throw new Error('刷新失败，请重试');
    };
    const invalidate = (change?: { viewId: string }) => invalidateViewManagement(client, context, views.data?.views.map(view => view.id) ?? [], change);
    return { views, catalog, refresh, invalidate };
}
