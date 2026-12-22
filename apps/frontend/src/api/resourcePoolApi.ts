import { useMutation, useQuery, useQueryClient, type UseQueryOptions } from '@tanstack/react-query';
import { request, type ApiRequestError } from '@/utils/request';

export interface ResourcePoolBusinessRef { id: string; name: string; parentId?: string; topLevelId?: string; topLevelName?: string; isOwner: boolean }
export interface ResourcePoolModuleRef { id: string; name: string; businessId: string }
export interface ResourcePoolPerson {
    userId: string; userKey: string; name: string; avatarUrl?: string;
    businesses: ResourcePoolBusinessRef[]; ownerBusinesses?: ResourcePoolBusinessRef[]; modules?: ResourcePoolModuleRef[]; module?: ResourcePoolModuleRef;
    role?: string; isOwner: boolean; version: number;
}
export interface ResourcePoolPeopleGroup { key: string; name: string; people?: ResourcePoolPerson[]; children?: ResourcePoolPeopleGroup[] }
export interface ResourcePoolPeopleResponse { list: ResourcePoolPerson[]; groups?: ResourcePoolPeopleGroup[] }
export type ResourcePoolGroupDimension = 'business' | 'role';
export interface ResourcePoolPeopleQuery { name?: string; businessIds?: string[]; noBusiness?: boolean; role?: string; noRole?: boolean; group?: boolean; groupBy?: ResourcePoolGroupDimension[] }
export interface ResourcePoolBusinessOption { id: string; name: string; parentId?: string; spaceId?: string; spaceName?: string }
export interface ResourcePoolModuleOption { id: string; name: string; businessId: string; status: string }
export interface ResourcePoolRoleOption { roleId: string; roleKey: string; roleName: string; description: string; category: string; sortOrder: number }
export interface ResourcePoolOptions { businesses: ResourcePoolBusinessOption[]; modules: ResourcePoolModuleOption[]; roles: ResourcePoolRoleOption[] }
export interface ResourcePoolPatch {
    businessIds?: string[];
    /** Independent first/second-level Owner IDs from the person's ownerBusinesses. */
    ownerBusinessIds?: string[];
    moduleIds?: string[];
    moduleId?: string | null;
    roleOverride?: string | null;
    isOwner?: boolean;
    version: number;
}
export interface ResourcePoolSyncRun { id: string; trigger: string; status: 'queued' | 'running' | 'succeeded' | 'failed'; startedAt?: string; completedAt?: string; addedCount?: number; removedCount?: number; errorCode?: string; errorMessage?: string }

export function filterResourcePoolModulesByBusinessIds(
    modules: ResourcePoolModuleOption[],
    businessIds: readonly string[],
): ResourcePoolModuleOption[] {
    const selectedBusinessIds = new Set(businessIds);
    return modules.filter((module) => selectedBusinessIds.has(module.businessId));
}

export const resourcePoolPeopleKey = (query: ResourcePoolPeopleQuery = {}) => ['resource-pool', 'people', query] as const;
export const resourcePoolOptionsKey = ['resource-pool', 'options'] as const;
export const resourcePoolLatestSyncRunKey = ['resource-pool', 'sync-runs', 'latest'] as const;

export function buildResourcePoolPeopleQuery(query: ResourcePoolPeopleQuery) {
    const params = new URLSearchParams();
    if (query.name?.trim()) params.set('name', query.name.trim());
    if (query.businessIds?.length) params.set('businessIds', query.businessIds.join(','));
    if (query.noBusiness) params.set('noBusiness', 'true');
    if (query.role?.trim()) params.set('role', query.role.trim());
    if (query.noRole) params.set('noRole', 'true');
    if (query.group) params.set('group', 'true');
    if (query.groupBy?.length) params.set('groupBy', query.groupBy.join(','));
    return params;
}
export async function fetchResourcePoolPeople(query: ResourcePoolPeopleQuery = {}) {
    const { data } = await request.get<ResourcePoolPeopleResponse>('/api/resource-pool/people', { params: buildResourcePoolPeopleQuery(query) });
    return data;
}
export async function fetchResourcePoolOptions() {
    const { data } = await request.get<ResourcePoolOptions>('/api/resource-pool/options');
    return data;
}
export async function patchResourcePoolPerson(userId: string, patch: ResourcePoolPatch) {
    const { data } = await request.patch<ResourcePoolPerson>(`/api/resource-pool/people/${encodeURIComponent(userId)}`, patch);
    return data;
}
export async function startResourcePoolSync() {
    const { data } = await request.post<{ runId: string }>('/api/resource-pool/sync-runs');
    return data;
}
export async function fetchResourcePoolSyncRun(runId: string) {
    const { data } = await request.get<ResourcePoolSyncRun>(`/api/resource-pool/sync-runs/${encodeURIComponent(runId)}`);
    return data;
}
export async function fetchResourcePoolLatestSyncRun() {
    const { data } = await request.get<ResourcePoolSyncRun | null>('/api/resource-pool/sync-runs/latest');
    return data;
}
export function useResourcePoolPeopleQuery(query: ResourcePoolPeopleQuery = {}, options?: Omit<UseQueryOptions<ResourcePoolPeopleResponse>, 'queryKey' | 'queryFn'>) {
    return useQuery({ queryKey: resourcePoolPeopleKey(query), queryFn: () => fetchResourcePoolPeople(query), ...options });
}
export function useResourcePoolOptionsQuery() {
    return useQuery({ queryKey: resourcePoolOptionsKey, queryFn: fetchResourcePoolOptions, staleTime: 5 * 60_000 });
}
export function useResourcePoolLatestSyncRunQuery() {
    return useQuery({ queryKey: resourcePoolLatestSyncRunKey, queryFn: fetchResourcePoolLatestSyncRun, staleTime: 30_000 });
}
export function usePatchResourcePoolPersonMutation() {
    const queryClient = useQueryClient();
    return useMutation({ mutationFn: ({ userId, patch }: { userId: string; patch: ResourcePoolPatch }) => patchResourcePoolPerson(userId, patch), onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ['resource-pool', 'people'] }); } });
}
export function getResourcePoolErrorCode(error: unknown) {
    return (error as ApiRequestError | undefined)?.apiCode ?? '';
}
