import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type SpaceStatus = 'ACTIVE' | 'INACTIVE';

export interface SpaceAdminMember {
    userId: string;
    username?: string;
    userKey?: string;
    avatarUrl?: string;
    department?: string;
}

export interface ManagedSpace {
    id: string;
    name: string;
    description?: string;
    status: SpaceStatus;
    createdBy?: string;
    createdByName?: string;
    createdByAvatarUrl?: string;
    updatedBy?: string;
    updatedByName?: string;
    createdAt: number;
    updatedAt: number;
    is_space_admin?: boolean;
    spaceAdmins?: SpaceAdminMember[];
    business?: Array<{
        id: string;
        name: string;
        configuredAt: number;
    }>;
}

export interface SpaceListQuery {
    status?: SpaceStatus;
    page?: number;
    pageSize?: number;
}

export interface SpaceListResponse {
    list: ManagedSpace[];
    total: number;
    page?: number;
    pageSize?: number;
}

export interface CreateSpaceInput {
    name: string;
    description?: string;
    status?: SpaceStatus;
    spaceAdmins?: SpaceAdminMember[];
}

export interface PatchSpaceInput {
    name?: string;
    description?: string;
    status?: SpaceStatus;
    spaceAdmins?: SpaceAdminMember[];
}

function appendSpaceSearchParams(sp: URLSearchParams, query?: SpaceListQuery) {
    if (!query) return;
    if (query.status) sp.set('status', query.status);
    if (query.page !== undefined) sp.set('page', String(query.page));
    if (query.pageSize !== undefined) sp.set('pageSize', String(query.pageSize));
}

export function spacesQueryKey(query?: SpaceListQuery) {
    return ['spaces', query?.status, query?.page, query?.pageSize] as const;
}

export async function fetchSpaces(query?: SpaceListQuery): Promise<SpaceListResponse> {
    const sp = new URLSearchParams();
    appendSpaceSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<SpaceListResponse>(qs ? `/api/spaces?${qs}` : '/api/spaces');
    const list = data.list ?? [];
    return {
        list,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

export function useSpacesQuery(query?: SpaceListQuery, enabled = true) {
    return useQuery({
        queryKey: spacesQueryKey(query),
        queryFn: () => fetchSpaces(query),
        enabled,
    });
}

export function useSpaceDetailQuery(id?: string) {
    return useQuery({
        queryKey: ['spaces', 'detail', id],
        queryFn: async () => {
            const { data } = await request.get<ManagedSpace>(`/api/spaces/${id}`);
            return data;
        },
        enabled: Boolean(id),
    });
}

export function useCreateSpaceMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (body: CreateSpaceInput) => {
            const { data } = await request.post<ManagedSpace>('/api/spaces', body);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['spaces'] });
        },
    });
}

export function usePatchSpaceMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, patch }: { id: string; patch: PatchSpaceInput }) => {
            const { data } = await request.patch<ManagedSpace>(`/api/spaces/${id}`, patch);
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['spaces'] });
            void queryClient.invalidateQueries({ queryKey: ['spaces', 'detail', variables.id] });
        },
    });
}

export function useDeleteSpaceMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.delete<{ id: string; message: string }>(`/api/spaces/${id}`);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['spaces'] });
        },
    });
}
