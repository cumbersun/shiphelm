import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { bugPatchShouldRefreshActivityTimeline, scheduleActivityTimelineRefresh } from '@/api/activityApi';
import type {
    BugDetail,
    BugResolution,
    BugRetrospectivePatch,
    BugSummary,
    BugsListQuery,
    BugsPageData,
    BugsQueryFilters,
    CreateBugInput,
} from '@/types/bug';

function appendFilters(sp: URLSearchParams, filters: BugsQueryFilters) {
    if (filters.projectId) sp.set('projectId', filters.projectId);
    if (filters.spaceId) sp.set('spaceId', filters.spaceId);
    if (filters.requirementId) sp.set('requirementId', filters.requirementId);
    if (filters.status) sp.set('status', filters.status);
    if (filters.noInStatus) sp.set('noInStatus', filters.noInStatus);
    if (filters.severity) sp.set('severity', filters.severity);
    if (filters.bugType) sp.set('bugType', filters.bugType);
    if (filters.clientType && filters.clientType.length > 0) sp.set('clientType', filters.clientType.join(','));
    if (filters.discoveryMethod) sp.set('discoveryMethod', filters.discoveryMethod);
    if (filters.discoveryPhase) sp.set('discoveryPhase', filters.discoveryPhase);
    if (filters.primaryBusinessId) sp.set('primaryBusinessId', filters.primaryBusinessId);
    if (filters.assigneeId) sp.set('assigneeId', filters.assigneeId);
    if (filters.discovererId) sp.set('discovererId', filters.discovererId);
    if (filters.keyword) sp.set('keyword', filters.keyword);
    if (filters.note) sp.set('note', filters.note);
    if (filters.mine) sp.set('mine', 'true');
}

export async function fetchBugs(query: BugsListQuery): Promise<BugsPageData> {
    const sp = new URLSearchParams();
    appendFilters(sp, query);
    if (query.page != null) sp.set('page', String(query.page));
    if (query.pageSize != null) sp.set('pageSize', String(query.pageSize));
    if (query.sortBy) sp.set('sortBy', query.sortBy);
    if (query.sortOrder) sp.set('sortOrder', query.sortOrder);
    const qs = sp.toString();
    const { data } = await request.get<BugsPageData>(`/api/bugs${qs ? `?${qs}` : ''}`);
    return data;
}

export async function fetchBugSummary(filters: BugsQueryFilters): Promise<BugSummary> {
    const sp = new URLSearchParams();
    appendFilters(sp, filters);
    const qs = sp.toString();
    const { data } = await request.get<BugSummary>(`/api/bugs/summary${qs ? `?${qs}` : ''}`);
    return data;
}

export async function fetchBugDetail(id: string): Promise<BugDetail> {
    const { data } = await request.get<BugDetail>(`/api/bugs/${id}`);
    return data;
}

export async function createBug(input: CreateBugInput): Promise<BugDetail> {
    const { data } = await request.post<BugDetail>('/api/bugs', input);
    return data;
}

export async function deleteBug(id: string): Promise<void> {
    await request.delete(`/api/bugs/${id}`);
}

export interface RemindBugInput {
    note?: string;
}

export interface RemindBugResult {
    sent: boolean;
    targetUserId: string;
    targetUserName: string;
}

export async function remindBug(id: string, input: RemindBugInput = {}): Promise<RemindBugResult> {
    const { data } = await request.post<RemindBugResult>(`/api/bugs/${encodeURIComponent(id)}/remind`, input);
    return data;
}

/**
 * BUG 列表刷新通知。
 *
 * 非分组列表是 TanStack query，invalidateQueries 就能命中；
 * 分组列表的数据在 useEntityCursorGrouping 自持的 state 里，invalidate 命中不到，
 * 只能靠这个事件通知它静默重载。
 */
export const BUG_LIST_REFRESH_EVENT = 'aicp:bug-list-refresh';

/** 导出给 Abee（limen）建 Bug 成功后复用——见 limenActionResultInvalidation.ts。 */
export function invalidateBugCollectionQueries(qc: ReturnType<typeof useQueryClient>) {
    void qc.invalidateQueries({ queryKey: ['bugs'] });
    void qc.invalidateQueries({ queryKey: ['bugs-tab-counts'] });
    void qc.invalidateQueries({ queryKey: ['bug-summary'] });
    window.dispatchEvent(new CustomEvent(BUG_LIST_REFRESH_EVENT));
}

export function useCreateBugMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: createBug,
        onSuccess: () => invalidateBugCollectionQueries(qc),
    });
}

export function useRemindBugMutation(id: string) {
    return useMutation({
        mutationFn: (input?: RemindBugInput) => remindBug(id, input ?? {}),
    });
}

/** PATCH /api/bugs/:id —— 字段全部 optional，与后端 UpdateBugReq 对齐 */
export interface PatchBugInput {
    title?: string;
    description?: string;
    severity?: string;
    bugType?: string;
    clientType?: string[];
    discoveryMethod?: string;
    discoveryPhase?: string;
    reproducible?: string;
    autoSource?: string;
    requirementId?: string;
    iterationId?: string;
    primaryBusinessId?: string;
    collaborationBusinessIds?: string[];
    assigneeUserIds?: string[];
    watchers?: string[];
    /** 缺陷根因（纯文本）；空串清空 */
    note?: string;
    /** 解决结果，只改 resolution.reason；空串清空 */
    resolutionReason?: string;
    /** 复盘逐字段 patch，null 清空 */
    retrospective?: BugRetrospectivePatch;
}

export async function patchBug(id: string, patch: PatchBugInput): Promise<BugDetail> {
    const { data } = await request.patch<BugDetail>(`/api/bugs/${id}`, patch);
    return data;
}

export function usePatchBugMutation(id: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (patch: PatchBugInput) => patchBug(id, patch),
        onSuccess: (next, patch) => {
            qc.setQueryData(['bug-detail', id], next);
            invalidateBugCollectionQueries(qc);
            if (bugPatchShouldRefreshActivityTimeline(patch)) {
                scheduleActivityTimelineRefresh(qc, 'bug', id);
            }
        },
    });
}

export interface UpdateBugStatusInput {
    status: string;
    resolution?: BugResolution;
    note?: string;
}

export async function updateBugStatus(id: string, input: UpdateBugStatusInput): Promise<BugDetail> {
    const { data } = await request.put<BugDetail>(`/api/bugs/${encodeURIComponent(id)}/status`, input);
    return data;
}

export function useUpdateBugStatusMutation(id: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (input: UpdateBugStatusInput) => updateBugStatus(id, input),
        onSuccess: (next) => {
            qc.setQueryData(['bug-detail', id], next);
            invalidateBugCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['workbench', 'work-items'] });
            scheduleActivityTimelineRefresh(qc, 'bug', id);
            scheduleActivityTimelineRefresh(qc, 'requirement', next.requirementId);
        },
    });
}

export function useBugSummaryQuery(filters: BugsQueryFilters, enabled = true) {
    return useQuery({
        queryKey: ['bug-summary', filters],
        queryFn: () => fetchBugSummary(filters),
        enabled,
        staleTime: 10_000,
    });
}

export function useBugDetailQuery(id: string | undefined) {
    return useQuery({
        queryKey: ['bug-detail', id],
        queryFn: () => fetchBugDetail(id as string),
        enabled: Boolean(id),
    });
}

// ===== BUG 枚举：GET /api/enums?entityType=bug&keys=... =====

/**
 * 后端枚举字段 field_key —— 以 enum_configs 表实际 DB 存储为准（驼峰），
 * 与 SQL doc 里的 snake_case 不一致。GET /api/enums?keys=bugType,clientType,... 是真源。
 */
export const BUG_ENUM_FIELD_KEYS = [
    'severity',
    'bugType',
    'clientType',
    'discoveryMethod',
    'discoveryPhase',
    'autoSource',
    'resolveResult',
    'notMissedTestReason',
] as const;

export type BugEnumFieldKey = (typeof BUG_ENUM_FIELD_KEYS)[number];

export interface BugEnumItem {
    key: string;
    cnValue: string;
    enValue: string;
}

export type BugEnumsMap = Record<BugEnumFieldKey, BugEnumItem[]>;

export async function fetchBugEnums(): Promise<BugEnumsMap> {
    const sp = new URLSearchParams();
    sp.set('entityType', 'bug');
    sp.set('keys', BUG_ENUM_FIELD_KEYS.join(','));
    const { data } = await request.get<Record<string, BugEnumItem[]>>(`/api/enums?${sp.toString()}`);
    const out = {} as BugEnumsMap;
    for (const key of BUG_ENUM_FIELD_KEYS) {
        out[key] = Array.isArray(data[key]) ? data[key] : [];
    }
    return out;
}

export function useBugEnumsQuery(options?: { enabled?: boolean }) {
    return useQuery({
        queryKey: ['bug-enums'],
        queryFn: fetchBugEnums,
        staleTime: 5 * 60 * 1000,
        enabled: options?.enabled ?? true,
    });
}

export type BugDocument = {
    id: string;
    kind: 'FILE' | 'LINK' | string;
    title?: string;
    source_url?: string;
    file_name?: string;
    format?: string;
    mime_type?: string;
    size_bytes?: number;
    created_at?: number;
    created_by?: string;
};

const bugDocumentsQueryKey = (bugId: string) => ['bug-documents', bugId] as const;

function invalidateBugDocumentQueries(qc: ReturnType<typeof useQueryClient>, bugId: string) {
    void qc.invalidateQueries({ queryKey: bugDocumentsQueryKey(bugId) });
}

export async function fetchBugDocuments(bugId: string): Promise<BugDocument[]> {
    const { data } = await request.get<BugDocument[]>(`/api/bugs/${encodeURIComponent(bugId)}/documents`);
    return Array.isArray(data) ? data : [];
}

export async function uploadBugDocument(bugId: string, input: { file: File; title?: string; format?: string }) {
    const form = new FormData();
    form.append('file', input.file, input.file.name);
    if (input.title) form.append('title', input.title);
    if (input.format) form.append('format', input.format);
    const { data } = await request.post<BugDocument>(
        `/api/bugs/${encodeURIComponent(bugId)}/documents`,
        form,
        {
            skipErrorToast: true,
            timeout: 120_000,
            transformRequest: [
                (body, headers) => {
                    if (body instanceof FormData) delete headers['Content-Type'];
                    return body;
                },
            ],
        },
    );
    return data;
}

export async function createBugDocumentLink(bugId: string, input: { title: string; url: string }) {
    const { data } = await request.post<BugDocument>(
        `/api/bugs/${encodeURIComponent(bugId)}/documents/links`,
        { title: input.title, url: input.url },
        { skipErrorToast: true },
    );
    return data;
}

export async function deleteBugDocument(bugId: string, documentId: string) {
    await request.delete(`/api/bugs/${encodeURIComponent(bugId)}/documents/${encodeURIComponent(documentId)}`, {
        skipErrorToast: true,
    });
}

export async function getBugDocumentContent(bugId: string, documentId: string): Promise<string> {
    const res = await fetch(`/api/bugs/${encodeURIComponent(bugId)}/documents/${encodeURIComponent(documentId)}/content`);
    if (!res.ok) throw new Error(`Failed to fetch document content: ${res.status}`);
    return res.text();
}

export function useBugDocumentsQuery(bugId: string) {
    return useQuery({
        queryKey: bugDocumentsQueryKey(bugId),
        queryFn: () => fetchBugDocuments(bugId),
        enabled: Boolean(bugId),
    });
}

export function useUploadBugDocumentMutation(bugId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (input: { file: File; title?: string; format?: string }) => uploadBugDocument(bugId, input),
        onSuccess: () => invalidateBugDocumentQueries(qc, bugId),
    });
}

export function useCreateBugDocumentLinkMutation(bugId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (input: { title: string; url: string }) => createBugDocumentLink(bugId, input),
        onSuccess: () => invalidateBugDocumentQueries(qc, bugId),
    });
}

export function useDeleteBugDocumentMutation(bugId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (documentId: string) => deleteBugDocument(bugId, documentId),
        onSuccess: () => invalidateBugDocumentQueries(qc, bugId),
    });
}
