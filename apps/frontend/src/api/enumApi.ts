import { useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';

export interface EnumItem {
    key: string;
    cnValue: string;
    enValue?: string;
    isActive?: boolean;
}

export type EnumMap = Record<string, EnumItem[]>;

interface EnumsPayload {
    data?: EnumMap;
    code?: number;
    message?: string;
}

export interface EnumsQuery {
    entityType: string;
    keys?: string[];
    showAll?: boolean;
}

function normalizeEnumsPayload(payload: EnumMap | EnumsPayload | undefined): EnumMap {
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return {};
    const nested = (payload as EnumsPayload).data;
    if (nested && typeof nested === 'object' && !Array.isArray(nested)) {
        return nested;
    }
    return payload as EnumMap;
}

export async function fetchEnums(query: EnumsQuery): Promise<EnumMap> {
    const sp = new URLSearchParams();
    sp.set('entityType', query.entityType);
    if (query.keys?.length) sp.set('keys', query.keys.join(','));
    if (query.showAll) sp.set('showAll', 'true');
    const { data } = await request.get<EnumMap | EnumsPayload>(`/api/enums?${sp.toString()}`, { skipErrorToast: true });
    return normalizeEnumsPayload(data);
}

export function useEnumsQuery(query: EnumsQuery, enabled = true) {
    return useQuery({
        queryKey: ['enums', query.entityType, query.keys ?? [], query.showAll ?? false] as const,
        queryFn: () => fetchEnums(query),
        enabled,
        staleTime: 5 * 60_000,
    });
}
