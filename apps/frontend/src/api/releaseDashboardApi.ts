import { useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';
import type {
    ReleaseDashboardAnomalyPage,
    ReleaseDashboardFilters,
    ReleaseDashboardRequirementPage,
    ReleaseDashboardResponse,
} from '@/types/releaseDashboard';

function appendFilters(params: URLSearchParams, filters: ReleaseDashboardFilters) {
    if (filters.clientType) params.set('clientType', filters.clientType);
    if (filters.spaceIds.length) params.set('spaceIds', filters.spaceIds.join(','));
    if (filters.businessIds.length) params.set('businessIds', filters.businessIds.join(','));
    if (filters.keyword?.trim()) params.set('keyword', filters.keyword.trim());
}

export function releaseDashboardQueryKey(filters: ReleaseDashboardFilters, todayPage: number) {
    return ['release-dashboard', filters.clientType ?? '', filters.spaceIds.join(','), filters.businessIds.join(','), filters.keyword?.trim() ?? '', todayPage] as const;
}

export function useReleaseDashboardQuery(filters: ReleaseDashboardFilters, todayPage: number) {
    return useQuery({
        queryKey: releaseDashboardQueryKey(filters, todayPage),
        queryFn: async ({ signal }) => {
            const params = new URLSearchParams({ todayPage: String(todayPage) });
            appendFilters(params, filters);
            const { data } = await request.get<ReleaseDashboardResponse>(`/api/release-dashboard?${params}`, { signal, skipErrorToast: true });
            return data;
        },
        placeholderData: (previousData) => previousData,
        refetchInterval: 60_000,
        refetchIntervalInBackground: false,
        refetchOnWindowFocus: true,
    });
}

export function useReleaseDashboardDayQuery(date: string | undefined, filters: ReleaseDashboardFilters, page: number) {
    return useQuery({
        queryKey: ['release-dashboard-day', date ?? '', filters.clientType ?? '', filters.spaceIds.join(','), filters.businessIds.join(','), filters.keyword?.trim() ?? '', page],
        queryFn: async ({ signal }) => {
            const params = new URLSearchParams({ page: String(page), pageSize: '20' });
            appendFilters(params, filters);
            const { data } = await request.get<ReleaseDashboardRequirementPage>(`/api/release-dashboard/days/${date}/requirements?${params}`, { signal, skipErrorToast: true });
            return data;
        },
        enabled: Boolean(date),
        refetchOnWindowFocus: true,
    });
}

export function useReleaseDashboardAnomaliesQuery(open: boolean, filters: ReleaseDashboardFilters, page: number) {
    return useQuery({
        queryKey: ['release-dashboard-anomalies', filters.clientType ?? '', filters.spaceIds.join(','), filters.businessIds.join(','), filters.keyword?.trim() ?? '', page],
        queryFn: async ({ signal }) => {
            const params = new URLSearchParams({ page: String(page), pageSize: '20' });
            appendFilters(params, filters);
            const { data } = await request.get<ReleaseDashboardAnomalyPage>(`/api/release-dashboard/anomalies?${params}`, { signal, skipErrorToast: true });
            return data;
        },
        enabled: open,
        refetchOnWindowFocus: true,
    });
}
