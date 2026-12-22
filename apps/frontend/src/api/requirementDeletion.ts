import { useSyncExternalStore } from 'react';
import { useIsMutating, useQueryClient, type QueryClient, type QueryKey } from '@tanstack/react-query';

export const REQUIREMENT_DELETE_MUTATION_KEY = ['delete-requirement'] as const;
const DELETED_REQUIREMENT_IDS_KEY = ['deleted-requirement-ids'] as const;

export function markRequirementDeleted(client: QueryClient, id: string) {
    client.setQueryData<readonly string[]>(DELETED_REQUIREMENT_IDS_KEY, (current) => (
        current?.includes(id) ? current : [...(current ?? []), id]
    ));
}

export function isRequirementDeleting(client: QueryClient, id: string | undefined): boolean {
    return Boolean(id && client.isMutating({
        mutationKey: REQUIREMENT_DELETE_MUTATION_KEY,
        predicate: (mutation) => mutation.state.variables === id,
    }));
}

export function useIsRequirementDeleting(id: string | undefined): boolean {
    const count = useIsMutating({
        mutationKey: REQUIREMENT_DELETE_MUTATION_KEY,
        predicate: (mutation) => Boolean(id && mutation.state.variables === id),
    });
    return count > 0;
}

export function useIsRequirementDeleted(id: string | undefined): boolean {
    const client = useQueryClient();
    return useSyncExternalStore(
        (onStoreChange) => client.getQueryCache().subscribe((event) => {
            if (event.query.queryKey[0] === DELETED_REQUIREMENT_IDS_KEY[0]) onStoreChange();
        }),
        () => Boolean(id && client.getQueryData<readonly string[]>(DELETED_REQUIREMENT_IDS_KEY)?.includes(id)),
        () => false,
    );
}

/** 删除进行中，以及删除成功后抽屉尚未卸载时，都不要再读这条需求。 */
export function useBlockRequirementRead(id: string | undefined): boolean {
    const deleting = useIsRequirementDeleting(id);
    const deleted = useIsRequirementDeleted(id);
    return deleting || deleted;
}

export function isDeletedRequirementQuery(queryKey: QueryKey, id: string): boolean {
    if (queryKey[0] === 'requirement' || queryKey[0] === 'requirement-node-schedules') {
        return queryKey[1] === id;
    }
    if (queryKey[0] === 'work-items' && queryKey[1] === 'requirement-documents') {
        return queryKey[2] === id;
    }
    if (queryKey[0] === 'work-items') {
        const scope = queryKey[1];
        return Boolean(scope && typeof scope === 'object' && 'requirementId' in scope && scope.requirementId === id);
    }
    return false;
}
