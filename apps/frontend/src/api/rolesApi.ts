import { useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';

export interface RoleCatalogItem {
    roleId: string;
    roleKey: string;
    roleName: string;
    category: string;
    sortOrder: number;
}

interface RoleCatalogResponse {
    list: RoleCatalogItem[];
}

interface UseRolesQueryOptions {
    includeAll?: boolean;
}

export function useRolesQuery(options: UseRolesQueryOptions = {}) {
    const includeAll = options.includeAll === true;
    return useQuery({
        queryKey: ['roles-catalog', { includeAll }],
        queryFn: async () => {
            const { data } = await request.get<RoleCatalogResponse>('/api/roles', {
                params: includeAll ? { includeAll: true } : undefined,
            });
            return data.list ?? [];
        },
    });
}
