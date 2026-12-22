import { useMutation, useQuery, useQueryClient, type UseQueryOptions } from '@tanstack/react-query';
import { request } from '@/utils/request';

// ---- User role scope types (docs/api/v1.0.0/17-用户维度权限管理.md) ----

export interface UserRoleScopeStaffRole {
    roleId: string;
    roleKey: string;
    roleName: string;
}

export interface UserRoleScopeSpace {
    spaceId: string;
    spaceName?: string;
}

export interface UserRoleScopeSystemAdmin {
    enabled: boolean;
    source: string;
}

export interface UserRoleScopeSpaceAdmin {
    spaces: UserRoleScopeSpace[];
    source: string;
}

export interface UserRoleScopeOwner {
    enabled: boolean;
    source: string;
}

export interface UserRoleScopeStaff {
    roles: UserRoleScopeStaffRole[];
    source: string;
}

export interface UserRoleScopeRoles {
    systemAdmin?: UserRoleScopeSystemAdmin;
    spaceAdmin?: UserRoleScopeSpaceAdmin;
    owner?: UserRoleScopeOwner;
    staff?: UserRoleScopeStaff;
}

export interface UserRoleScopeItem {
    userId: string;
    userKey: string;
    username: string;
    avatarUrl?: string;
    roles: UserRoleScopeRoles;
}

export interface UserRoleScopeListResponse {
    list: UserRoleScopeItem[];
    total: number;
    page?: number;
    pageSize?: number;
}

export interface UserRoleScopesQuery {
    userId?: string;
    keyword?: string;
    spaceId?: string;
    page?: number;
    pageSize?: number;
}

export interface BatchPutUserRoleScopeItem {
    userId: string;
    systemAdmin: boolean;
    spaceAdminSpaceIds?: string[];
    owner?: boolean;
}

export interface BatchPutUserRoleScopesInput {
    spaceId?: string;
    items: BatchPutUserRoleScopeItem[];
}

export interface BatchPutUserRoleScopesResponse {
    results: Array<{
        userId: string;
        ok: boolean;
        error?: {
            code: string;
            message: string;
        };
    }>;
}

// ---- Query keys ----

export function userRoleScopesQueryKey(params?: UserRoleScopesQuery) {
    return [
        'user-role-scopes',
        params?.userId,
        params?.keyword,
        params?.spaceId,
        params?.page,
        params?.pageSize,
    ] as const;
}

// ---- Fetch functions ----

export async function fetchUserRoleScopes(params?: UserRoleScopesQuery): Promise<UserRoleScopeListResponse> {
    const sp = new URLSearchParams();
    if (params?.userId) sp.set('userId', params.userId);
    if (params?.keyword) sp.set('keyword', params.keyword);
    if (params?.spaceId) sp.set('spaceId', params.spaceId);
    if (params?.page !== undefined) sp.set('page', String(params.page));
    if (params?.pageSize !== undefined) sp.set('pageSize', String(params.pageSize));
    const qs = sp.toString();
    const { data } = await request.get<UserRoleScopeListResponse>(
        qs ? `/api/user-role-scopes?${qs}` : '/api/user-role-scopes',
    );
    const list = (data.list ?? []).map((item) => {
        const roles = item.roles ?? {};
        return {
            ...item,
            roles: {
                ...roles,
                spaceAdmin: roles.spaceAdmin
                    ? { ...roles.spaceAdmin, spaces: roles.spaceAdmin.spaces ?? [] }
                    : { spaces: [], source: 'ROLE_ASSIGNMENT' },
                owner: roles.owner ?? { enabled: false, source: 'ROLE_ASSIGNMENT' },
                staff: roles.staff
                    ? { ...roles.staff, roles: roles.staff.roles ?? [] }
                    : { roles: [], source: 'LOGIN_BIND' },
            },
        };
    });
    return {
        list,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

// ---- Hooks ----

export function useUserRoleScopesQuery(
    params?: UserRoleScopesQuery,
    options?: Omit<UseQueryOptions<UserRoleScopeListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: userRoleScopesQueryKey(params),
        queryFn: () => fetchUserRoleScopes(params),
        ...options,
    });
}

export function useBatchPutUserRoleScopesMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (body: BatchPutUserRoleScopesInput) => {
            const { data } = await request.put<BatchPutUserRoleScopesResponse>('/api/user-role-scopes:batch', body);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['user-role-scopes'] });
            void queryClient.invalidateQueries({ queryKey: ['users'] });
        },
    });
}
