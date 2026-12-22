import {
    useMutation,
    useQuery,
    useQueryClient,
    type UseQueryOptions,
} from '@tanstack/react-query';
import { request } from '@/utils/request';

export type UserGroupType = 'NORMAL' | 'SYSTEM_ADMIN' | 'SPACE_ADMIN' | 'OWNER';

export interface UserGroupBusinessPermission {
    businessId: string;
    businessName?: string;
    parentBusinessId?: string;
    parentBusinessName?: string;
    permissionGroupId?: string;
    permissionGroupName?: string;
}

export interface UserGroup {
    id: string;
    spaceId?: string;
    spaceName?: string;
    name: string;
    description?: string;
    groupType: UserGroupType;
    businessPermissions?: UserGroupBusinessPermission[];
    memberCount?: number;
    createdBy: string;
    createdByName?: string;
    createdByAvatarUrl?: string;
    createdAt: number;
    updatedAt: number;
    updatedBy?: string;
    updatedByName?: string;
}

export interface UserGroupMember {
    id: string;
    userGroupId?: string;
    userId: string;
    userKey: string;
    username: string;
    avatarUrl?: string;
    department?: string;
    joinedBy: string;
    joinedByName?: string;
    joinedAt: number;
}

export interface UserGroupListQuery {
    spaceId?: string;
    groupType?: UserGroupType;
    page?: number;
    pageSize?: number;
}

export interface UserGroupListResponse {
    list: UserGroup[];
    total: number;
    page?: number;
    pageSize?: number;
}

export interface UserGroupMemberListQuery {
    page?: number;
    pageSize?: number;
}

export interface UserGroupMemberListResponse {
    list: UserGroupMember[];
    total: number;
    page?: number;
    pageSize?: number;
}

export interface CreateUserGroupInput {
    spaceId?: string;
    name: string;
    description?: string;
    groupType?: UserGroupType;
    businessPermissions?: UserGroupBusinessPermission[];
}

export type PatchUserGroupInput = Partial<Omit<CreateUserGroupInput, 'spaceId'>>;

function appendUserGroupSearchParams(sp: URLSearchParams, query?: UserGroupListQuery) {
    if (!query) return;
    if (query.spaceId) sp.set('spaceId', query.spaceId);
    if (query.groupType) sp.set('groupType', query.groupType);
    if (query.page !== undefined) sp.set('page', String(query.page));
    if (query.pageSize !== undefined) sp.set('pageSize', String(query.pageSize));
}

function appendMemberSearchParams(sp: URLSearchParams, query?: UserGroupMemberListQuery) {
    if (!query) return;
    if (query.page !== undefined) sp.set('page', String(query.page));
    if (query.pageSize !== undefined) sp.set('pageSize', String(query.pageSize));
}

export function userGroupsQueryKey(query?: UserGroupListQuery) {
    return [
        'user-groups',
        query?.spaceId,
        query?.groupType,
        query?.page,
        query?.pageSize,
    ] as const;
}

export function userGroupMembersQueryKey(userGroupId?: string, query?: UserGroupMemberListQuery) {
    return ['user-groups', userGroupId, 'members', query?.page, query?.pageSize] as const;
}

export async function fetchUserGroups(query?: UserGroupListQuery): Promise<UserGroupListResponse> {
    const sp = new URLSearchParams();
    appendUserGroupSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<UserGroupListResponse>(qs ? `/api/user-groups?${qs}` : '/api/user-groups');
    const list = data.list ?? [];
    return {
        list,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

export function useUserGroupsQuery(
    query?: UserGroupListQuery,
    options?: Omit<UseQueryOptions<UserGroupListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: userGroupsQueryKey(query),
        queryFn: () => fetchUserGroups(query),
        ...options,
    });
}

export function useUserGroupDetailQuery(
    id?: string,
    options?: Omit<UseQueryOptions<UserGroup>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: ['user-groups', 'detail', id],
        queryFn: async () => {
            const { data } = await request.get<UserGroup>(`/api/user-groups/${id}`);
            return data;
        },
        ...options,
        enabled: Boolean(id) && (options?.enabled ?? true),
    });
}

export function useUserGroupMembersQuery(
    userGroupId?: string,
    query?: UserGroupMemberListQuery,
    options?: Omit<UseQueryOptions<UserGroupMemberListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: userGroupMembersQueryKey(userGroupId, query),
        queryFn: async () => {
            const sp = new URLSearchParams();
            appendMemberSearchParams(sp, query);
            const qs = sp.toString();
            const { data } = await request.get<UserGroupMemberListResponse>(
                qs ? `/api/user-groups/${userGroupId}/members?${qs}` : `/api/user-groups/${userGroupId}/members`,
            );
            const list = data.list ?? [];
            return {
                list,
                total: data.total ?? list.length,
                page: data.page,
                pageSize: data.pageSize,
            };
        },
        ...options,
        enabled: Boolean(userGroupId) && (options?.enabled ?? true),
    });
}

export function useCreateUserGroupMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (body: CreateUserGroupInput) => {
            const { data } = await request.post<UserGroup>('/api/user-groups', body);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['user-groups'] });
        },
    });
}

export function usePatchUserGroupMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, patch }: { id: string; patch: PatchUserGroupInput }) => {
            const { data } = await request.patch<UserGroup>(`/api/user-groups/${id}`, patch);
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['user-groups'] });
            void queryClient.invalidateQueries({ queryKey: ['user-groups', variables.id, 'members'] });
        },
    });
}

export function useDeleteUserGroupMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.delete<{ id: string; message: string }>(`/api/user-groups/${id}`);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['user-groups'] });
        },
    });
}

export function useAddUserGroupMemberMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ userGroupId, userId }: { userGroupId: string; userId: string }) => {
            const { data } = await request.post<UserGroupMember>(`/api/user-groups/${userGroupId}/members`, { userId });
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['user-groups'] });
            void queryClient.invalidateQueries({ queryKey: ['user-groups', variables.userGroupId, 'members'] });
        },
    });
}

export function useRemoveUserGroupMemberMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ userGroupId, userId }: { userGroupId: string; userId: string }) => {
            const { data } = await request.delete<null>(`/api/user-groups/${userGroupId}/members/${userId}`);
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['user-groups'] });
            void queryClient.invalidateQueries({ queryKey: ['user-groups', variables.userGroupId, 'members'] });
        },
    });
}
