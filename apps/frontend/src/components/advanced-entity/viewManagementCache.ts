import type { QueryClient } from '@tanstack/react-query';
import type { EntityViewContext } from './advancedEntityTypes';

/** Scope ordinary mutations to one view; folder mutations refresh inherited permissions in the space. */
export async function invalidateViewManagement(
    client: QueryClient,
    context: EntityViewContext,
    viewIds: string[],
    change?: { viewId: string },
) {
    const spaceId = context.spaceId ?? '';
    const userId = context.currentUserId ?? '';
    const knownViews = new Set(viewIds);
    await Promise.all([
        client.invalidateQueries({ queryKey: ['view-management-list', spaceId, userId] }),
        client.invalidateQueries({ queryKey: ['view-management-catalog', spaceId, userId] }),
        client.invalidateQueries({ predicate: query => {
            if (query.queryKey[0] !== 'query-view-detail') return false;
            if (change) return query.queryKey[1] === change.viewId;
            const data = query.state.data as { spaceId?: string } | undefined;
            return data?.spaceId === spaceId || knownViews.has(String(query.queryKey[1]));
        } }),
    ]);
}
