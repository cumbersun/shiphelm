import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { UseQueryResult } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type CommandTargetType =
    | 'page'
    | 'space'
    | 'project'
    | 'requirement'
    | 'task'
    | 'bug'
    | 'query_view'
    | 'resource_calendar_view';

export interface GlobalSearchResult {
    type: Exclude<CommandTargetType, 'page'>;
    targetId: string;
    title: string;
    subtitle?: string;
    number?: string;
    spaceId?: string;
    spaceName?: string;
    projectId?: string;
    projectName?: string;
    requirementId?: string;
    requirementName?: string;
    cardId?: string;
    entity?: string;
    status?: string;
    statusLabel?: string;
    priority?: string;
    priorityLabel?: string;
    personId?: string;
    personName?: string;
    updatedAt?: number;
    score: number;
}

export interface GlobalSearchFacetOption {
    value: string;
    label: string;
    count: number;
}

export interface GlobalSearchFacets {
    statuses?: GlobalSearchFacetOption[];
    priorities?: GlobalSearchFacetOption[];
}

export interface GlobalSearchResponse {
    list: GlobalSearchResult[];
    total?: number;
    hasMore?: boolean;
    facets?: GlobalSearchFacets;
    unavailableSources?: string[];
}

export interface GlobalSearchInput {
    q: string;
    currentSpaceId: string;
    targetType?: 'requirement' | 'task' | 'bug' | 'project' | 'query_view' | 'resource_calendar_view';
    statuses?: string[];
    priorities?: string[];
    personId?: string;
}

export interface NavigationFavorite {
    id: string;
    targetType: CommandTargetType;
    targetId?: string;
    pageKey?: string;
    spaceId?: string;
    spaceName?: string;
    projectId?: string;
    projectName?: string;
    requirementId?: string;
    requirementName?: string;
    cardId?: string;
    entity?: string;
    number?: string;
    title: string;
    createdAt: string;
    updatedAt: string;
    lastUsedAt: string;
}

export interface TestCaseAccessCapability {
    enabled: boolean;
    available_business_ids: string[];
}

export interface NavigationCapabilities {
    canCreateRequirement: boolean;
    canCreateBug: boolean;
    /** 用例管理能力位；缺失或 enabled=false 时整个入口隐藏 */
    testCaseAccess?: TestCaseAccessCapability;
}

export interface PutNavigationFavoriteInput {
    targetType: CommandTargetType;
    targetId?: string;
    pageKey?: string;
    spaceId?: string;
    title: string;
}

export async function fetchGlobalSearch(q: string, currentSpaceId: string, signal?: AbortSignal): Promise<GlobalSearchResponse>;
export async function fetchGlobalSearch(input: GlobalSearchInput, signal?: AbortSignal): Promise<GlobalSearchResponse>;
export async function fetchGlobalSearch(
    inputOrQuery: GlobalSearchInput | string,
    spaceOrSignal?: string | AbortSignal,
    legacySignal?: AbortSignal,
) {
    const input: GlobalSearchInput = typeof inputOrQuery === 'string'
        ? { q: inputOrQuery, currentSpaceId: String(spaceOrSignal ?? '') }
        : inputOrQuery;
    const signal = typeof inputOrQuery === 'string' ? legacySignal : spaceOrSignal as AbortSignal | undefined;
    const params = new URLSearchParams({ q: input.q, currentSpaceId: input.currentSpaceId });
    if (input.targetType) params.set('targetType', input.targetType);
    input.statuses?.forEach((value) => params.append('status', value));
    input.priorities?.forEach((value) => params.append('priority', value));
    if (input.personId) params.set('personId', input.personId);
    const { data } = await request.get<GlobalSearchResponse>(`/api/global-search?${params.toString()}`, {
        signal,
        skipErrorToast: true,
    });
    return {
        list: data.list ?? [],
        total: data.total ?? data.list?.length ?? 0,
        hasMore: data.hasMore ?? false,
        facets: data.facets,
        unavailableSources: data.unavailableSources ?? [],
    };
}

export function useGlobalSearchQuery(q: string, currentSpaceId?: string, enabled?: boolean): UseQueryResult<GlobalSearchResponse>;
export function useGlobalSearchQuery(input: Omit<GlobalSearchInput, 'currentSpaceId'> & { currentSpaceId?: string }, enabled?: boolean): UseQueryResult<GlobalSearchResponse>;
export function useGlobalSearchQuery(
    inputOrQuery: (Omit<GlobalSearchInput, 'currentSpaceId'> & { currentSpaceId?: string }) | string,
    spaceOrEnabled?: string | boolean,
    legacyEnabled = true,
) {
    const input = typeof inputOrQuery === 'string'
        ? { q: inputOrQuery, currentSpaceId: typeof spaceOrEnabled === 'string' ? spaceOrEnabled : undefined }
        : inputOrQuery;
    const enabled = typeof inputOrQuery === 'string'
        ? legacyEnabled
        : (typeof spaceOrEnabled === 'boolean' ? spaceOrEnabled : true);
    return useQuery({
        queryKey: ['global-search', input],
        queryFn: ({ signal }) => {
            if (!input.currentSpaceId) throw new Error('current space is required');
            return fetchGlobalSearch({ ...input, currentSpaceId: input.currentSpaceId }, signal);
        },
        enabled: enabled && (input.q.trim().length > 0 || Boolean(input.targetType)) && Boolean(input.currentSpaceId),
        placeholderData: (previous) => previous,
        staleTime: 15_000,
        retry: 1,
    });
}

export function useNavigationFavoritesQuery(enabled = true) {
    return useQuery({
        queryKey: ['navigation-favorites'],
        queryFn: async () => {
            const { data } = await request.get<{ list: NavigationFavorite[] }>('/api/navigation/favorites', { skipErrorToast: true });
            return data.list ?? [];
        },
        enabled,
        staleTime: 30_000,
        retry: 1,
    });
}

const NAV_CAPABILITIES_STORAGE_PREFIX = 'navCapabilities:v1:';

function readCachedNavigationCapabilities(key: string): NavigationCapabilities | undefined {
    try {
        const raw = window.localStorage.getItem(NAV_CAPABILITIES_STORAGE_PREFIX + key);
        if (!raw) return undefined;
        const parsed = JSON.parse(raw) as NavigationCapabilities;
        return typeof parsed === 'object' && parsed !== null ? parsed : undefined;
    } catch {
        return undefined;
    }
}

function writeCachedNavigationCapabilities(key: string, value: NavigationCapabilities) {
    try {
        window.localStorage.setItem(NAV_CAPABILITIES_STORAGE_PREFIX + key, JSON.stringify(value));
    } catch {
        // 存储满/隐私模式：静默放弃，仅失去首帧种子
    }
}

/**
 * 导航能力位。spaceId 可省略：testCaseAccess 与空间无关（后端对无/未知 spaceId 同样下发），
 * 省略时 queryKey 稳定、Layout 与用例页共享同一份缓存；canCreate* 需要空间时才传 spaceId。
 * localStorage 持久化上次结果作 initialData（initialDataUpdatedAt=0 → 首帧即渲染、挂载即后台校准）：
 * 侧边栏「用例管理」入口因此与静态菜单同帧出现，而不是等一次网络往返后弹入。
 * 仅作 UI 显隐种子——数据可见性始终由后端强制（未放量/无权一律 404），
 * 回滚放量或切换账号时入口会在校准后消失（亚秒级闪现，可接受）。
 */
export function useNavigationCapabilitiesQuery(spaceId?: string, enabled = true) {
    const storageKey = spaceId || 'global';
    return useQuery({
        queryKey: ['navigation-capabilities', spaceId ?? ''],
        queryFn: async () => {
            const params = new URLSearchParams();
            if (spaceId) params.set('spaceId', spaceId);
            const { data } = await request.get<NavigationCapabilities>(`/api/navigation/capabilities?${params.toString()}`, { skipErrorToast: true });
            writeCachedNavigationCapabilities(storageKey, data);
            return data;
        },
        enabled,
        initialData: () => readCachedNavigationCapabilities(storageKey),
        initialDataUpdatedAt: 0,
        staleTime: 30_000,
        retry: 1,
    });
}

export function usePutNavigationFavoriteMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: PutNavigationFavoriteInput) => {
            const { data } = await request.put<NavigationFavorite>('/api/navigation/favorites', input);
            return data;
        },
        onSuccess: () => queryClient.invalidateQueries({ queryKey: ['navigation-favorites'] }),
    });
}

export function useDeleteNavigationFavoriteMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => request.delete(`/api/navigation/favorites/${encodeURIComponent(id)}`),
        onSuccess: () => queryClient.invalidateQueries({ queryKey: ['navigation-favorites'] }),
    });
}

export async function touchNavigationFavorite(id: string) {
    await request.post(`/api/navigation/favorites/${encodeURIComponent(id)}/touch`, undefined, { skipErrorToast: true });
}
