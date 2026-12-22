/**
 * 空间 Skill 管理 API（Lark 文档 18 节）
 * @see https://gtglobal.jp.larksuite.com/wiki/FS0pwAWSCiMK7Hk78umjSHdZpSg
 * 前缀：/api/spaces/:spaceId/skill-management
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import {
    applySkillFavoriteState,
    buildSkillFavoritePath,
    findSkillFavoriteState,
    optimisticFavoriteState,
    restoreSkillFavoriteState,
    type SkillFavoriteState,
} from './skillFavoriteCache';
import { shouldRetrySkillDetailQuery, skillDetailPath, spaceSkillsBase } from './spaceSkillApiPaths';

export type SkillVisibility = 'PRIVATE' | 'USERS_GRANTS' | 'PUBLIC';

export interface SkillOverviewCard {
    title: string;
    description: string;
}

export interface SkillOverview {
    oneLineOverview: string;
    capabilities?: SkillOverviewCard[];
    outcomes?: SkillOverviewCard[];
    suitableScenarios: string[];
    unsuitableScenarios: string[];
    requiredInputs: string[];
    expectedOutputs: string[];
}

export interface SpaceSkillCardSkillItem {
    skillId: string;
    skillKey: string;
    name: string;
    displayName: string;
    description?: string;
    applicableAudienceScenarios?: string;
    usageFlows: string[];
    visibility: SkillVisibility;
    canEdit: boolean;
}

export interface SpaceSkillCardRow {
    templateId: string;
    templateName: string;
    templateNodeId: string;
    nodeCode: string;
    cardTitle: string;
    roleId: string;
    roleName: string;
    series?: string;
    skills?: SpaceSkillCardSkillItem[];
}

export interface SpaceSkillCardsPagedResponse {
    total: number;
    page: number;
    pageSize: number;
    list: SpaceSkillCardRow[];
}

export type SpaceSkillCardPickItem = Omit<SpaceSkillCardRow, 'skills'>;

export interface BatchPatchSkillItem {
    skillId: string;
    name?: string;
    displayName?: string;
    description?: string;
    category?: string;
    version?: string;
    changeLog?: string;
    applicableAudienceScenarios?: string;
    usageFlows?: string[];
    skillResourceUrl?: string;
    templateNodeIds?: string[];
    overview?: SkillOverview;
}

export interface BatchPatchSkillsBody {
    spaceId: string;
    skills: BatchPatchSkillItem[];
}

export interface BatchPatchSkillsResult {
    updated: Array<{ skillId: string; name?: string; updatedAt: number }>;
    failed: Array<{ skillId: string; reason: string }>;
}

export interface CreateSkillItem {
    skillKey?: string;
    name: string;
    displayName?: string;
    description?: string;
    category?: string;
    version?: string;
    changeLog?: string;
    applicableAudienceScenarios?: string;
    usageFlows?: string[];
    visibility?: SkillVisibility;
    skillResourceUrl?: string;
    templateNodeIds?: string[];
    extraFolder?: string;
    extraSource?: string;
    extraFrontmatterName?: string;
    skillDir?: string;
    skillPath?: string;
    overview?: SkillOverview;
}

export interface BatchCreateSkillsBody {
    spaceId: string;
    skills: CreateSkillItem[];
}

export interface BatchCreateSkillsResult {
    created: Array<{ skillId: string; name: string; visibility: SkillVisibility; createdAt: number }>;
    failed: Array<{ skillId?: string; reason?: string }>;
}

export interface ImportSkillsManifest {
    spaceId: string;
    rootDir?: string;
    skills: CreateSkillItem[];
}

export interface SkillCardRef {
    templateNodeId: string;
    templateName: string;
    cardTitle: string;
    roleName: string;
    series?: string;
}

export interface SkillGrantedUser {
    id: string;
    username: string;
    department?: string;
    avatarUrl?: string;
}

export interface SkillChangeLogItem {
    version: string;
    note: string;
    createdAt?: number;
    createdBy?: string;
    createdByName?: string;
    createdByAvatarUrl?: string;
}

export interface SkillVisibilityChangeLogItem {
    fromVisibility: SkillVisibility;
    toVisibility: SkillVisibility;
    changedAt: number;
    changedBy: string;
    changedByName?: string;
}

export interface SkillUsageRecordItem {
    taskId: string;
    workItemId?: string;
    taskTitle?: string;
    userId: string;
    userName?: string;
    userAvatarUrl?: string;
    createdAt: number;
}

export interface SkillWithCardsItem {
    skillId: string;
    skillKey: string;
    name: string;
    callCount: number;
    favoriteCount: number;
    isFavorited: boolean;
    displayName: string;
    description?: string;
    category?: string;
    version?: string;
    changeLogs?: SkillChangeLogItem[];
    applicableAudienceScenarios?: string;
    usageFlows: string[];
    visibility: SkillVisibility;
    canEdit: boolean;
    linkedCards: SkillCardRef[];
    grantedUserIds?: string[];
    grantedUsers?: SkillGrantedUser[];
    spaceId?: string;
    createdAt?: number;
    updatedAt?: number;
    createdBy?: string;
    createdByName?: string;
    createdByAvatarUrl?: string;
    overview?: SkillOverview;
}

export interface SkillWithCardsResponse {
    total: number;
    page: number;
    pageSize: number;
    list: SkillWithCardsItem[];
}

export interface SkillDetailResponse {
    skillId: string;
    skillKey: string;
    name: string;
    displayName: string;
    description?: string;
    category?: string;
    version?: string;
    status?: string;
    visibility: SkillVisibility;
    callCount: number;
    favoriteCount: number;
    isFavorited: boolean;
    applicableAudienceScenarios?: string;
    usageFlows: string[];
    createdBy?: string;
    createdByName?: string;
    createdByAvatarUrl?: string;
    createdAt?: number;
    updatedAt?: number;
    spaceId?: string;
    overview?: SkillOverview;
    visibilityChangeLogs: SkillVisibilityChangeLogItem[];
    usageRecords: SkillUsageRecordItem[];
}

export interface SkillFavoriteResponse {
    skillId: string;
    isFavorited: boolean;
    favoriteCount: number;
}

export interface PatchSkillVisibilityBody {
    visibility: SkillVisibility;
}

export interface SkillUploadResultItem {
    resourceUrl: string;
    storageObjectId?: string;
    storageResourceUrl?: string;
    fileName: string;
    fileSize?: number;
    mimeType?: string;
    rootDir?: string;
    skillDir?: string;
    skillPath?: string;
    parsedSkillKey?: string;
    parsedName?: string;
    parsedDescription?: string;
}

export interface SkillAIAnalysisResult {
    overview: SkillOverview;
    model: string;
}

function cardsBase(spaceId: string) {
    return `/api/spaces/${encodeURIComponent(spaceId)}/skill-management/cards`;
}

function skillsBase(spaceId: string) {
    return spaceSkillsBase(spaceId);
}

export function spaceSkillCardsQueryKey(spaceId: string, withSkills: boolean, page?: number, pageSize?: number) {
    return ['spaceSkillCards', spaceId, withSkills, page ?? 1, pageSize ?? 20] as const;
}

export async function fetchSpaceSkillCards(
    spaceId: string,
    opts: {
        withSkills: boolean;
        templateNodeId?: string;
        nodeCode?: string;
        page?: number;
        pageSize?: number;
    },
): Promise<SpaceSkillCardsPagedResponse | SpaceSkillCardPickItem[]> {
    const sp = new URLSearchParams();
    sp.set('withSkills', opts.withSkills ? 'true' : 'false');
    if (opts.templateNodeId) sp.set('templateNodeId', opts.templateNodeId);
    if (opts.nodeCode) sp.set('nodeCode', opts.nodeCode);
    if (opts.withSkills) {
        if (opts.page != null) sp.set('page', String(opts.page));
        if (opts.pageSize != null) sp.set('pageSize', String(opts.pageSize));
    }
    const { data } = await request.get<SpaceSkillCardsPagedResponse | SpaceSkillCardPickItem[]>(
        `${cardsBase(spaceId)}?${sp.toString()}`,
    );
    return data;
}

export function useSpaceSkillCardsQuery(
    spaceId: string | undefined,
    opts: { withSkills: boolean; page?: number; pageSize?: number },
) {
    return useQuery({
        queryKey: spaceSkillCardsQueryKey(spaceId ?? '', opts.withSkills, opts.page, opts.pageSize),
        queryFn: () => fetchSpaceSkillCards(spaceId!, opts),
        enabled: Boolean(spaceId),
    });
}

export async function patchSpaceSkills(spaceId: string, body: BatchPatchSkillsBody): Promise<BatchPatchSkillsResult> {
    const { data } = await request.patch<BatchPatchSkillsResult>(skillsBase(spaceId), body);
    return data;
}

export async function patchSpaceSkillsWithFile(
    spaceId: string,
    body: BatchPatchSkillsBody,
    file: File,
): Promise<BatchPatchSkillsResult> {
    const fd = new FormData();
    fd.append('spaceId', spaceId);
    fd.append('file', file, file.name);
    fd.append('manifest', JSON.stringify(body));
    const { data } = await request.patch<BatchPatchSkillsResult>(skillsBase(spaceId), fd, {
        transformRequest: [
            (formBody, headers) => {
                if (formBody instanceof FormData) {
                    delete headers['Content-Type'];
                }
                return formBody;
            },
        ],
    });
    return data;
}

export async function createSpaceSkills(spaceId: string, body: BatchCreateSkillsBody): Promise<BatchCreateSkillsResult> {
    const { data } = await request.post<BatchCreateSkillsResult>(skillsBase(spaceId), body);
    return data;
}

export async function createSpaceSkillsWithFile(
    spaceId: string,
    body: BatchCreateSkillsBody,
    file: File,
): Promise<BatchCreateSkillsResult> {
    const fd = new FormData();
    fd.append('spaceId', spaceId);
    fd.append('file', file, file.name);
    fd.append('manifest', JSON.stringify(body));
    const { data } = await request.post<BatchCreateSkillsResult>(skillsBase(spaceId), fd, {
        transformRequest: [
            (formBody, headers) => {
                if (formBody instanceof FormData) {
                    delete headers['Content-Type'];
                }
                return formBody;
            },
        ],
    });
    return data;
}

export async function patchSkillVisibility(
    spaceId: string,
    skillId: string,
    body: PatchSkillVisibilityBody,
): Promise<{ skillId: string; visibility: SkillVisibility; updatedAt: number }> {
    const { data } = await request.patch<{ skillId: string; visibility: SkillVisibility; updatedAt: number }>(
        `${skillsBase(spaceId)}/${encodeURIComponent(skillId)}/visibility`,
        body,
    );
    return data;
}

export async function deleteSpaceSkill(spaceId: string, skillId: string): Promise<{ id: string; message: string }> {
    const { data } = await request.delete<{ id: string; message: string }>(
        `${skillsBase(spaceId)}/${encodeURIComponent(skillId)}`,
    );
    return data;
}

function normalizeUploadPayload(data: SkillUploadResultItem | SkillUploadResultItem[]): SkillUploadResultItem[] {
    if (Array.isArray(data)) return data;
    return [data];
}

export async function uploadSkillFiles(spaceId: string, files: File[]): Promise<SkillUploadResultItem[]> {
    const fd = new FormData();
    fd.append('spaceId', spaceId);
    files.forEach((f) => fd.append('files', f, f.name));
    const { data } = await request.post<SkillUploadResultItem | SkillUploadResultItem[]>(`${skillsBase(spaceId)}/upload`, fd, {
        transformRequest: [
            (body, headers) => {
                if (body instanceof FormData) {
                    delete headers['Content-Type'];
                }
                return body;
            },
        ],
    });
    return normalizeUploadPayload(data);
}

export async function importSkillZip(spaceId: string, file: File, manifest: ImportSkillsManifest): Promise<BatchCreateSkillsResult> {
    const fd = new FormData();
    fd.append('spaceId', spaceId);
    fd.append('file', file, file.name);
    fd.append('manifest', JSON.stringify(manifest));
    const { data } = await request.post<BatchCreateSkillsResult>(`${skillsBase(spaceId)}/import`, fd, {
        transformRequest: [
            (body, headers) => {
                if (body instanceof FormData) {
                    delete headers['Content-Type'];
                }
                return body;
            },
        ],
    });
    return data;
}

export function usePatchSpaceSkillsMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (body: Omit<BatchPatchSkillsBody, 'spaceId'>) => {
            if (!spaceId) throw new Error('spaceId required');
            return patchSpaceSkills(spaceId, { spaceId, ...body });
        },
        onMutate: async (body) => {
            if (!spaceId) return;
            await qc.cancelQueries({ queryKey: ['spaceSkillCards', spaceId] });
            const key = spaceSkillCardsQueryKey(spaceId, true, 1, 200);
            const previous = qc.getQueryData(key);
            qc.setQueryData(key, (old: SpaceSkillCardsPagedResponse | SpaceSkillCardPickItem[] | undefined) => {
                if (!old || !Array.isArray((old as SpaceSkillCardsPagedResponse).list)) return old;
                const paged = old as SpaceSkillCardsPagedResponse;
                const patchMap = new Map(body.skills.map((s) => [s.skillId, s]));
                return {
                    ...paged,
                    list: paged.list.map((card) => ({
                        ...card,
                        skills: (card.skills ?? []).map((skill) => {
                            const patch = patchMap.get(skill.skillId);
                            if (!patch) return skill;
                            return {
                                ...skill,
                                ...(patch.name != null && { name: patch.name, displayName: patch.name }),
                                ...(patch.description != null && { description: patch.description }),
                                ...(patch.applicableAudienceScenarios != null && { applicableAudienceScenarios: patch.applicableAudienceScenarios }),
                                ...(patch.usageFlows != null && { usageFlows: patch.usageFlows }),
                            };
                        }),
                    })),
                };
            });
            return { previous };
        },
        onError: (_err, _body, ctx) => {
            if (spaceId && ctx?.previous !== undefined) {
                qc.setQueryData(spaceSkillCardsQueryKey(spaceId, true, 1, 200), ctx.previous);
            }
        },
        onSettled: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function usePatchSpaceSkillsWithFileMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: ({ body, file }: { body: Omit<BatchPatchSkillsBody, 'spaceId'>; file: File }) => {
            if (!spaceId) throw new Error('spaceId required');
            return patchSpaceSkillsWithFile(spaceId, { spaceId, ...body }, file);
        },
        onSuccess: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function useCreateSpaceSkillsMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (body: Omit<BatchCreateSkillsBody, 'spaceId'>) => {
            if (!spaceId) throw new Error('spaceId required');
            return createSpaceSkills(spaceId, { spaceId, ...body });
        },
        onSuccess: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function useCreateSpaceSkillsWithFileMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: ({ body, file }: { body: Omit<BatchCreateSkillsBody, 'spaceId'>; file: File }) => {
            if (!spaceId) throw new Error('spaceId required');
            return createSpaceSkillsWithFile(spaceId, { spaceId, ...body }, file);
        },
        onSuccess: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function useImportSkillZipMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: ({ file, manifest }: { file: File; manifest: Omit<ImportSkillsManifest, 'spaceId'> }) => {
            if (!spaceId) throw new Error('spaceId required');
            return importSkillZip(spaceId, file, { spaceId, ...manifest });
        },
        onSuccess: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function usePatchSkillVisibilityMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: ({ skillId, body }: { skillId: string; body: PatchSkillVisibilityBody }) => {
            if (!spaceId) throw new Error('spaceId required');
            return patchSkillVisibility(spaceId, skillId, body);
        },
        onMutate: async ({ skillId, body }) => {
            if (!spaceId) return;
            await qc.cancelQueries({ queryKey: ['spaceSkillCards', spaceId] });
            const key = spaceSkillCardsQueryKey(spaceId, true, 1, 200);
            const previous = qc.getQueryData(key);
            qc.setQueryData(key, (old: SpaceSkillCardsPagedResponse | SpaceSkillCardPickItem[] | undefined) => {
                if (!old || !Array.isArray((old as SpaceSkillCardsPagedResponse).list)) return old;
                const paged = old as SpaceSkillCardsPagedResponse;
                return {
                    ...paged,
                    list: paged.list.map((card) => ({
                        ...card,
                        skills: (card.skills ?? []).map((skill) =>
                            skill.skillId === skillId ? { ...skill, visibility: body.visibility } : skill,
                        ),
                    })),
                };
            });
            return { previous };
        },
        onError: (_err, _vars, ctx) => {
            if (spaceId && ctx?.previous !== undefined) {
                qc.setQueryData(spaceSkillCardsQueryKey(spaceId, true, 1, 200), ctx.previous);
            }
        },
        onSettled: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function useDeleteSpaceSkillMutation(spaceId: string | undefined) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (skillId: string) => {
            if (!spaceId) throw new Error('spaceId required');
            return deleteSpaceSkill(spaceId, skillId);
        },
        onSuccess: () => {
            if (spaceId) {
                qc.invalidateQueries({ queryKey: ['spaceSkillCards', spaceId] });
                qc.invalidateQueries({ queryKey: ['spaceSkills', spaceId] });
            }
        },
    });
}

export function spaceSkillsQueryKey(spaceId: string) {
    return ['spaceSkills', spaceId] as const;
}

export async function fetchSpaceSkills(spaceId: string): Promise<SkillWithCardsResponse> {
    const { data } = await request.get<SkillWithCardsResponse>(skillsBase(spaceId), {
        params: { pageSize: 9999 },
    });
    return data;
}

export function useSpaceSkillsQuery(spaceId: string | undefined) {
    return useQuery({
        queryKey: spaceSkillsQueryKey(spaceId ?? ''),
        queryFn: () => fetchSpaceSkills(spaceId!),
        enabled: Boolean(spaceId),
    });
}

// ===================== 全局 Skill 管理（不关联空间） =====================
// 走 /api/skill-management/*；组织级=组织全员、所有空间可见，个人级=仅创建者可见。

const GLOBAL_SKILLS_BASE = '/api/skill-management/skills';
const GLOBAL_CARDS_BASE = '/api/skill-management/cards';
const GLOBAL_SKILLS_QUERY_KEY = ['globalSkills'] as const;

const formDataTransform = [
    (body: unknown, headers: Record<string, string>) => {
        if (body instanceof FormData) delete headers['Content-Type'];
        return body;
    },
];

export function globalSkillCardsQueryKey(withSkills: boolean, page?: number, pageSize?: number) {
    return ['globalSkillCards', withSkills, page ?? 1, pageSize ?? 20] as const;
}

export async function fetchGlobalSkillCards(opts: {
    withSkills: boolean;
    templateNodeId?: string;
    nodeCode?: string;
    page?: number;
    pageSize?: number;
}): Promise<SpaceSkillCardsPagedResponse | SpaceSkillCardPickItem[]> {
    const sp = new URLSearchParams();
    sp.set('withSkills', opts.withSkills ? 'true' : 'false');
    if (opts.templateNodeId) sp.set('templateNodeId', opts.templateNodeId);
    if (opts.nodeCode) sp.set('nodeCode', opts.nodeCode);
    if (opts.withSkills) {
        if (opts.page != null) sp.set('page', String(opts.page));
        if (opts.pageSize != null) sp.set('pageSize', String(opts.pageSize));
    }
    const { data } = await request.get<SpaceSkillCardsPagedResponse | SpaceSkillCardPickItem[]>(
        `${GLOBAL_CARDS_BASE}?${sp.toString()}`,
    );
    return data;
}

export function useGlobalSkillCardsQuery(opts: { withSkills: boolean; page?: number; pageSize?: number }) {
    return useQuery({
        queryKey: globalSkillCardsQueryKey(opts.withSkills, opts.page, opts.pageSize),
        queryFn: () => fetchGlobalSkillCards(opts),
    });
}

export async function fetchGlobalSkills(): Promise<SkillWithCardsResponse> {
    const { data } = await request.get<SkillWithCardsResponse>(GLOBAL_SKILLS_BASE, {
        params: { pageSize: 9999 },
    });
    return data;
}

export function useGlobalSkillsQuery() {
    return useQuery({ queryKey: GLOBAL_SKILLS_QUERY_KEY, queryFn: fetchGlobalSkills });
}

export function globalSkillDetailQueryKey(skillId?: string | null) {
    return ['globalSkillDetail', skillId ?? ''] as const;
}

export async function fetchGlobalSkillDetail(skillId: string, spaceId?: string | null): Promise<SkillDetailResponse> {
    const { data } = await request.get<SkillDetailResponse>(skillDetailPath(skillId, spaceId));
    return data;
}

export function useGlobalSkillDetailQuery(skillId?: string | null, spaceId?: string | null, enabled = true) {
    return useQuery({
        queryKey: [...globalSkillDetailQueryKey(skillId), spaceId ?? ''] as const,
        queryFn: () => fetchGlobalSkillDetail(skillId!, spaceId),
        enabled: Boolean(enabled && skillId),
        retry: shouldRetrySkillDetailQuery,
    });
}
export interface SetSkillFavoriteVariables {
    skillId: string;
    favorite: boolean;
    workItemId?: string;
}

function isSkillFavoriteCacheKey(queryKey: readonly unknown[]) {
    return queryKey[0] === 'globalSkills'
        || queryKey[0] === 'globalSkillDetail'
        || (queryKey[0] === 'work-items' && queryKey[2] === 'skills');
}

export function useSetSkillFavoriteMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ skillId, favorite, workItemId }: SetSkillFavoriteVariables) => {
            const path = buildSkillFavoritePath(skillId, workItemId);
            const response = favorite
                ? await request.put<SkillFavoriteState>(path, undefined, { skipErrorToast: true })
                : await request.delete<SkillFavoriteState>(path, { skipErrorToast: true });
            return response.data;
        },
        onMutate: async ({ skillId, favorite }) => {
            await qc.cancelQueries({ predicate: (query) => isSkillFavoriteCacheKey(query.queryKey) });
            const snapshots = qc.getQueriesData({ predicate: (query) => isSkillFavoriteCacheKey(query.queryKey) });
            for (const [queryKey, cached] of snapshots) {
                if (cached === undefined) continue;
                const current = findSkillFavoriteState(cached, skillId);
                const optimistic = optimisticFavoriteState(
                    current?.isFavorited ?? !favorite,
                    current?.favoriteCount ?? 0,
                    favorite,
                );
                qc.setQueryData(queryKey, applySkillFavoriteState(cached, { skillId, ...optimistic }));
            }
            return { snapshots };
        },
        onError: (_error, { skillId }, context) => {
            for (const [queryKey, cached] of context?.snapshots ?? []) {
                const current = qc.getQueryData(queryKey);
                if (current !== undefined) {
                    qc.setQueryData(queryKey, restoreSkillFavoriteState(current, cached, skillId));
                }
            }
        },
        onSuccess: (state) => {
            for (const [queryKey, cached] of qc.getQueriesData({ predicate: (query) => isSkillFavoriteCacheKey(query.queryKey) })) {
                if (cached !== undefined) qc.setQueryData(queryKey, applySkillFavoriteState(cached, state));
            }
        },
    });
}

function useInvalidateGlobalSkills() {
    const qc = useQueryClient();
    return () => {
        void qc.invalidateQueries({ queryKey: ['globalSkillCards'] });
        void qc.invalidateQueries({ queryKey: GLOBAL_SKILLS_QUERY_KEY });
        void qc.invalidateQueries({ queryKey: ['globalSkillDetail'] });
    };
}

export function useGlobalPatchSkillsMutation() {
    const invalidate = useInvalidateGlobalSkills();
    return useMutation({
        mutationFn: async (body: Omit<BatchPatchSkillsBody, 'spaceId'>) => {
            const { data } = await request.patch<BatchPatchSkillsResult>(GLOBAL_SKILLS_BASE, { spaceId: '', ...body });
            return data;
        },
        onSuccess: () => invalidate(),
    });
}

export function useGlobalPatchSkillsWithFileMutation() {
    const invalidate = useInvalidateGlobalSkills();
    return useMutation({
        mutationFn: async ({ body, file }: { body: Omit<BatchPatchSkillsBody, 'spaceId'>; file: File }) => {
            const fd = new FormData();
            fd.append('file', file, file.name);
            fd.append('manifest', JSON.stringify({ spaceId: '', ...body }));
            const { data } = await request.patch<BatchPatchSkillsResult>(GLOBAL_SKILLS_BASE, fd, {
                transformRequest: formDataTransform,
            });
            return data;
        },
        onSuccess: () => invalidate(),
    });
}

export function useGlobalCreateSkillsMutation() {
    const invalidate = useInvalidateGlobalSkills();
    return useMutation({
        mutationFn: async (body: Omit<BatchCreateSkillsBody, 'spaceId'>) => {
            const { data } = await request.post<BatchCreateSkillsResult>(GLOBAL_SKILLS_BASE, { spaceId: '', ...body });
            return data;
        },
        onSuccess: () => invalidate(),
    });
}

export function useGlobalCreateSkillsWithFileMutation() {
    const invalidate = useInvalidateGlobalSkills();
    return useMutation({
        mutationFn: async ({ body, file }: { body: Omit<BatchCreateSkillsBody, 'spaceId'>; file: File }) => {
            const fd = new FormData();
            fd.append('file', file, file.name);
            fd.append('manifest', JSON.stringify({ spaceId: '', ...body }));
            const { data } = await request.post<BatchCreateSkillsResult>(GLOBAL_SKILLS_BASE, fd, {
                transformRequest: formDataTransform,
            });
            return data;
        },
        onSuccess: () => invalidate(),
    });
}

export function useGlobalImportSkillZipMutation() {
    const invalidate = useInvalidateGlobalSkills();
    return useMutation({
        mutationFn: async ({ file, manifest }: { file: File; manifest: Omit<ImportSkillsManifest, 'spaceId'> }) => {
            const fd = new FormData();
            fd.append('file', file, file.name);
            fd.append('manifest', JSON.stringify({ spaceId: '', ...manifest }));
            const { data } = await request.post<BatchCreateSkillsResult>(`${GLOBAL_SKILLS_BASE}/import`, fd, {
                transformRequest: formDataTransform,
            });
            return data;
        },
        onSuccess: () => invalidate(),
    });
}

export function useGlobalPatchSkillVisibilityMutation() {
    const invalidate = useInvalidateGlobalSkills();
    return useMutation({
        mutationFn: async ({ skillId, body }: { skillId: string; body: PatchSkillVisibilityBody }) => {
            const { data } = await request.patch<{ skillId: string; visibility: SkillVisibility; updatedAt: number }>(
                `${GLOBAL_SKILLS_BASE}/${encodeURIComponent(skillId)}/visibility`,
                body,
            );
            return data;
        },
        onSuccess: () => invalidate(),
    });
}

export function useGlobalDeleteSkillMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (skillId: string) => {
            const { data } = await request.delete<{ id: string; message: string }>(
                `${GLOBAL_SKILLS_BASE}/${encodeURIComponent(skillId)}`,
            );
            return data;
        },
        onSuccess: (_data, skillId) => {
            void qc.invalidateQueries({ queryKey: ['globalSkillCards'] });
            void qc.invalidateQueries({ queryKey: GLOBAL_SKILLS_QUERY_KEY });
            qc.removeQueries({ queryKey: globalSkillDetailQueryKey(skillId) });
        },
    });
}

export async function uploadGlobalSkillFiles(files: File[]): Promise<SkillUploadResultItem[]> {
    const fd = new FormData();
    files.forEach((f) => fd.append('files', f, f.name));
    const { data } = await request.post<SkillUploadResultItem | SkillUploadResultItem[]>(`${GLOBAL_SKILLS_BASE}/upload`, fd, {
        transformRequest: formDataTransform,
    });
    return normalizeUploadPayload(data);
}

export async function analyzeGlobalSkillContent(input: { name?: string; description?: string; content: string }): Promise<SkillAIAnalysisResult> {
    const { data } = await request.post<SkillAIAnalysisResult>(`${GLOBAL_SKILLS_BASE}/analyze`, input, {
        timeout: 120_000,
    });
    return data;
}
