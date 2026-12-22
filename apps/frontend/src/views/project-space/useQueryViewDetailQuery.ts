import { useQuery } from '@tanstack/react-query';
import { fetchQueryView } from '@/api/queryPlatformApi';
import { queryViewDetailQueryKey } from './queryViewQuickFilterModel';

export function useQueryViewDetailQuery(viewId: string, enabled: boolean) {
    const query = useQuery({
        queryKey: queryViewDetailQueryKey(viewId),
        queryFn: () => fetchQueryView(viewId),
        enabled: Boolean(viewId) && enabled,
        refetchOnMount: 'always',
        refetchOnWindowFocus: false,
    });

    // Cached data may predate a save in another mounted page. Only initialize
    // the editable draft from the response fetched for this visit.
    return { ...query, hydrationData: query.isFetchedAfterMount && query.isSuccess ? query.data : undefined };
}
