import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export interface NexusMapping {
    id: string;
    projectId: string;
    wikiId: string;
    wikiName: string;
    retrievalPolicy: Record<string, unknown>;
    materialPolicy: Record<string, unknown>;
    enabled: boolean;
    updatedAt: number;
}

export interface NexusBusinessLineRef {
    id: string;
    name: string;
}

export interface NexusWiki {
    id: string;
    name: string;
    description: string;
    businessIds?: string[];
    businessLines?: NexusBusinessLineRef[];
}

export interface NexusDocument {
    id?: string;
    title: string;
    path: string;
    contentRaw: string;
    contentRendered?: string;
    updatedAt?: string;
}

export interface NexusWikiContextDocument {
    wikiId: string;
    status: 'empty' | 'pending' | 'ready' | 'failed' | string;
    state?: 'sufficient' | 'insufficient' | string;
    document: string;
    updatedAt?: string;
}

export interface NexusDocumentSummary {
    id?: string;
    title: string;
    path: string;
    summary?: string;
    updatedAt?: string;
}

export interface NexusDocumentListResponse {
    items: NexusDocumentSummary[];
}

export interface CreateNexusWikiInput {
    displayName: string;
    classification: string;
    businessIds?: string[];
}

export interface CreatedNexusWiki {
    id: string;
    displayName: string;
    classification?: string;
}

export interface NexusMaterialItemInput {
    url?: string;
    title?: string;
    slug?: string;
}

export interface UploadNexusMaterialsInput {
    items: NexusMaterialItemInput[];
}

export interface NexusMaterialUploadItem {
    index: number;
    status: string;
    result?: Record<string, unknown>;
    error?: Record<string, unknown>;
}

export interface UploadNexusMaterialsResponse {
    wikiId: string;
    total: number;
    succeeded: number;
    failed: number;
    items: NexusMaterialUploadItem[];
}

export interface GrantNexusWikiUserInput {
    identity: string;
    permission: string;
}

export interface GrantNexusWikiUsersInput {
    identity?: string;
    permission?: string;
    users?: GrantNexusWikiUserInput[];
}

export interface GrantNexusWikiBusinessLinesInput {
    businessIds: string[];
    permission?: string;
}

export interface GrantNexusWikiBusinessLinesResponse {
    grantedCount: number;
}

export interface NexusUser {
    id?: string;
    name?: string;
    email?: string;
    identity?: string;
    avatarUrl?: string;
}

export interface NexusUserListResponse {
    items: NexusUser[];
}

export async function fetchNexusUsers(query?: string, limit = 20) {
    const sp = new URLSearchParams();
    sp.set('q', query?.trim() ?? '');
    sp.set('limit', String(limit));
    const { data } = await request.get<NexusUserListResponse>(`/api/nexus/users?${sp.toString()}`);
    return data;
}

export interface NexusWikiPermissionUser {
    identity: string;
    email?: string | null;
    displayName?: string | null;
    avatarUrl?: string | null;
    status: string;
    permission: 'Read' | 'Write';
    grantedAt: string;
}

export interface NexusWikiUsersResponse {
    wikiId: string;
    users: NexusWikiPermissionUser[];
}

export interface PatchProjectNexusMappingInput {
    wikiId: string;
    wikiName?: string;
    retrievalPolicy?: Record<string, unknown>;
    materialPolicy?: Record<string, unknown>;
    enabled: boolean;
}

export function useProjectNexusMappingQuery(projectId?: string | null, enabled = true) {
    return useQuery({
        queryKey: ['project-nexus-mapping', projectId],
        enabled: Boolean(enabled && projectId),
        queryFn: async () => {
            const { data } = await request.get<NexusMapping>(`/api/projects/${projectId}/nexus-mapping`);
            return data;
        },
    });
}

export function usePatchProjectNexusMappingMutation(projectId?: string | null) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: PatchProjectNexusMappingInput) => {
            if (!projectId) throw new Error('project id is required');
            const { data } = await request.patch<NexusMapping>(`/api/projects/${projectId}/nexus-mapping`, input);
            return data;
        },
        onSettled: () => {
            void queryClient.invalidateQueries({ queryKey: ['project-nexus-mapping', projectId] });
        },
    });
}

export function usePatchAnyProjectNexusMappingMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ projectId, input }: { projectId: string; input: PatchProjectNexusMappingInput }) => {
            const { data } = await request.patch<NexusMapping>(`/api/projects/${projectId}/nexus-mapping`, input);
            return data;
        },
        onSettled: (_data, _error, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['project-nexus-mapping', variables?.projectId] });
        },
    });
}

export interface EnsureProjectNexusWikiResponse {
    projectId: string;
    wikiId: string;
    wikiName?: string;
    created: boolean;
}

// 一键补建项目 Nexus wiki：用于历史项目（CreateProject 自动建库之前的存量项目）。
// 后端幂等；前端调完后刷新 project-nexus-mapping / project-detail 缓存。
export function useEnsureProjectNexusWikiMutation(projectId?: string | null) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async () => {
            if (!projectId) throw new Error('projectId is required');
            const { data } = await request.post<EnsureProjectNexusWikiResponse>(
                `/api/projects/${projectId}/nexus-wiki:ensure`,
            );
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['project-nexus-mapping', projectId] });
            void queryClient.invalidateQueries({ queryKey: ['project-detail', projectId] });
            void queryClient.invalidateQueries({ queryKey: ['nexus-wikis'] });
        },
    });
}

export function useNexusWikisQuery(type = 'business') {
    return useQuery({
        queryKey: ['nexus-wikis', type],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (type.trim()) sp.set('type', type.trim());
            const query = sp.toString();
            const { data } = await request.get<NexusWiki[]>(`/api/nexus/wikis${query ? `?${query}` : ''}`);
            return data;
        },
    });
}

export function useCreateNexusWikiMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: CreateNexusWikiInput) => {
            const { data } = await request.post<CreatedNexusWiki>('/api/nexus/wikis', input);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['nexus-wikis'] });
        },
    });
}

export function useDeleteNexusWikiMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (wikiId: string) => {
            const { data } = await request.delete<{ ok: boolean }>(`/api/nexus/wikis/${wikiId}`);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['nexus-wikis'] });
        },
    });
}

export function useNexusDocumentQuery(wikiId?: string | null, path?: string | null, enabled = true) {
    return useQuery({
        queryKey: ['nexus-document', wikiId, path],
        enabled: Boolean(enabled && wikiId && path?.trim()),
        queryFn: async () => {
            const sp = new URLSearchParams();
            sp.set('path', path?.trim() ?? '');
            const { data } = await request.get<NexusDocument>(`/api/nexus/wikis/${wikiId}/document?${sp.toString()}`);
            return data;
        },
    });
}

export function useNexusWikiContextDocumentQuery(wikiId?: string | null, enabled = true) {
    return useQuery({
        queryKey: ['nexus-wiki-context-document', wikiId],
        enabled: Boolean(enabled && wikiId),
        retry: false,
        queryFn: async () => {
            const { data } = await request.get<NexusWikiContextDocument>(`/api/nexus/wikis/${wikiId}/context-document`, {
                skipErrorToast: true,
                // Wiki 上下文是详情页可选区块：401 只代表当前 Wiki 无权限，不应触发整页登出循环。
                skipAuthRedirect: true,
            });
            return data;
        },
    });
}

export function useNexusDocumentsQuery(wikiId?: string | null, prefix?: string, limit = 500, enabled = true) {
    return useQuery({
        queryKey: ['nexus-documents', wikiId, prefix, limit],
        enabled: Boolean(enabled && wikiId),
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (prefix?.trim()) sp.set('prefix', prefix.trim());
            sp.set('limit', String(limit));
            const { data } = await request.get<NexusDocumentListResponse>(`/api/nexus/wikis/${wikiId}/documents?${sp.toString()}`);
            return data;
        },
    });
}

export function useUploadNexusMaterialsMutation() {
    return useMutation({
        mutationFn: async ({ wikiId, input }: { wikiId: string; input: UploadNexusMaterialsInput }) => {
            const { data } = await request.post<UploadNexusMaterialsResponse>(`/api/nexus/wikis/${wikiId}/materials`, input);
            return data;
        },
    });
}

export function useUploadNexusMaterialFilesMutation() {
    return useMutation({
        mutationFn: async ({ wikiId, files, itemsJson }: { wikiId: string; files: File[]; itemsJson?: string }) => {
            const form = new FormData();
            files.forEach((file) => form.append('files', file));
            if (itemsJson?.trim()) form.append('items', itemsJson.trim());
            const { data } = await request.post<UploadNexusMaterialsResponse>(`/api/nexus/wikis/${wikiId}/materials`, form, {
                headers: { 'Content-Type': 'multipart/form-data' },
            });
            return data;
        },
    });
}

export function useGrantNexusWikiUsersMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ wikiId, input }: { wikiId: string; input: GrantNexusWikiUsersInput }) => {
            const { data } = await request.post<{ ok: boolean }>(`/api/nexus/wikis/${wikiId}/permissions/users`, input);
            return data;
        },
        onSuccess: (_data, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['nexus-wiki-users', variables.wikiId] });
        },
    });
}


export function useGrantNexusWikiBusinessLinesMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ wikiId, input }: { wikiId: string; input: GrantNexusWikiBusinessLinesInput }) => {
            const { data } = await request.post<GrantNexusWikiBusinessLinesResponse>(
                `/api/nexus/wikis/${wikiId}/permissions/business-lines`,
                input,
            );
            return data;
        },
        onSuccess: (_data, variables) => {
            void queryClient.invalidateQueries({ queryKey: ['nexus-wiki-users', variables.wikiId] });
        },
    });
}

export function useNexusWikiUsersQuery(wikiId?: string | null, enabled = true) {
    return useQuery({
        queryKey: ['nexus-wiki-users', wikiId],
        enabled: Boolean(enabled && wikiId),
        queryFn: async () => {
            const { data } = await request.get<NexusWikiUsersResponse>(`/api/nexus/wikis/${wikiId}/users`);
            return data;
        },
    });
}

export function useNexusUsersQuery(query?: string, limit = 20, enabled = true) {
    return useQuery({
        queryKey: ['nexus-users', query, limit],
        enabled: Boolean(enabled && query?.trim()),
        queryFn: () => fetchNexusUsers(query, limit),
    });
}
