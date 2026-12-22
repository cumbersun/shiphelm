import { analytics, REQUIREMENT_EVENTS, analyticsErrorCode } from '@/lib/analytics';
/**
 * @file src/api/requirementApi.ts
 * @module api
 * @description 需求与项目领域的前端查询、变更接口和共享数据类型。
 * @owner miquel-fe
 */
import {
    useInfiniteQuery,
    useMutation,
    useQuery,
    useQueryClient,
    type InfiniteData,
    type QueryClient,
    type UseQueryOptions,
} from '@tanstack/react-query';
import { useCallback, useRef } from 'react';
import { syncQueriesAfterProjectDelete } from '@/api/projectDeleteQuerySync';
import { request } from '@/utils/request';
import { REQUIREMENT_DELETE_MUTATION_KEY, isDeletedRequirementQuery, markRequirementDeleted, useBlockRequirementRead } from './requirementDeletion';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { feedbackRequirementAttemptScope, readFeedbackRequirementAttempts, writeFeedbackRequirementAttempts } from './feedbackRequirementAttempts';
import { fetchDashboardRequirements } from '@/api/dashboardApi';
import { syncSavedRequirementContent } from './requirementContentCache';
import type { RequirementInfoReviewDetail } from './requirementReviewApi';
import { requirementPatchShouldRefreshActivityTimeline, scheduleActivityTimelineRefresh } from '@/api/activityApi';
import type {
    RequirementsPageQuery,
    RequirementsPageResponse,
} from '@/types/requirementList';
import type {
    CardDetail,
    CardDetailAssignee,
    CardDetailDocument,
    CardLifecycleStatus,
    CardMemberProgress,
    CardScheduleItemInput,
    Priority,
    Requirement,
    RequirementMemberRole,
    RequirementDocumentPhase,
    RequirementTaskManagementResponse,
    RoleParticipants,
} from '@/types/requirementWorkflow';
import type { RequirementArtifactKind, RequirementArtifactType } from '@/types/requirementArtifact';
import type { WorkItemTag } from '@/types/tag';
import { fetchAllProjectMemberPages, mergePatchedProjectMemberGroup } from './projectMemberModel';

export const DEFAULT_REQUIREMENTS_PAGE_SIZE = 10;

export const REQUIREMENT_LIST_REFRESH_EVENT = 'aicp:list-refresh';

/** 导出给 Abee（limen）写需求成功后复用——见 limenActionResultInvalidation.ts（T75）。 */
export function invalidateRequirementCollectionQueries(qc: QueryClient) {
    void qc.invalidateQueries({ queryKey: ['requirements'] });
    void qc.invalidateQueries({ queryKey: ['workbench-my-requirements'] });
    void qc.invalidateQueries({ queryKey: ['my-node-calendar'] });
    // 需求管理页的列表不是 TanStack query（AdvancedEntityListPage 自持 state），
    // invalidateQueries 命中不到它，只能靠这个全局事件通知它重新拉取。
    window.dispatchEvent(new CustomEvent(REQUIREMENT_LIST_REFRESH_EVENT));
}

/**
 * T75：项目列表页（ProjectSpaceProjectsPage）的数据是页面自持的 useQuery + useEntityCursorGrouping，
 * 刷新逻辑 refreshProjectList 也只在页面内部，外部没有任何入口——非分组态还能靠
 * invalidateQueries(['projects']) 命中，分组态谁都刷不动（手动路径同样刷不动，不是 limen 独有）。
 * 这里补一个与需求列表对称的全局事件，页面监听后调它自己的 refreshProjectList，两条路径一起受益。
 */
export const PROJECT_LIST_REFRESH_EVENT = 'aicp:project-list-refresh';

export function invalidateProjectCollectionQueries(qc: QueryClient) {
    void qc.invalidateQueries({ queryKey: ['projects'] });
    void qc.invalidateQueries({ queryKey: ['projects-summary'] });
    window.dispatchEvent(new CustomEvent(PROJECT_LIST_REFRESH_EVENT));
}

export type RequirementListFiltersInput = Pick<
    RequirementsPageQuery,
    'mine' | 'title' | 'projectId' | 'status' | 'projectName'
>;

export async function fetchRequirementsPage(
    query: RequirementsPageQuery,
): Promise<RequirementsPageResponse & { items: Requirement[] }> {
    const data = await fetchDashboardRequirements(query);
    return {
        ...data,
        items: data.list,
    };
}

export interface Project {
    id: string;
    projectKey: string;
    projectNo?: string;
    projectCode?: string;
    name: string;
    description?: string;
    background?: string;
    scope?: string;
    includeScope?: string;
    excludeScope?: string;
    businessGoal?: string;
    positioning?: string;
    benefitAchievement?: string;
    status: string;
    ownerUserId?: string[];
    startDate?: string;
    endDate?: string;
    createdAt: number;
    updatedAt: number;
    spaceId?: string;
    spaceName?: string;
    priority?: string;
    projectLevel?: string;
    healthStatus?: string;
    progressDescription?: string;
    milestone?: string;
    projectType?: string;
    projectSource?: string;
    implementationStatus?: string;
    fiscalQuarter?: string;
    progress?: string;
    targetCompletionRate?: number;
    memberUsernames?: string[];
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
    businessName?: string;
    knowledgeBaseId?: string;
    owners?: ProjectDetailOwner[];
    owner?: ProjectDetailOwner;
    plannedDeliveryDate?: number | null;
    plannedClosedDate?: number | null;
    approvalDate?: number | null;
    closedDate?: number | null;
    projectClosed?: boolean;
    effort?: ProjectEffort;
    members?: ProjectDetailMemberRole[];
    requirementCount?: number;
    relatedProjectIds?: string[];
    relatedProjects?: ProjectRelatedProject[];
    tags?: WorkItemTag[];
}

export interface ProjectRelatedProject {
    id: string;
    projectKey?: string;
    name: string;
    status?: string;
}

export interface ProjectEffort {
    actualDays?: number | null;
}

export interface ProjectDetailOwner {
    id: string;
    userKey?: string;
    username: string;
    avatarUrl?: string;
    department?: string;
}

export interface ProjectDetailMemberUser {
    id: string;
    userId: string;
    userKey: string;
    username: string;
    avatarUrl?: string;
    department?: string;
    isPrimary: boolean;
    joinedAt: number;
    memberType?: ProjectMemberType;
}

export interface ProjectDetailMemberRole {
    roleId?: string;
    roleKey: string;
    roleName: string;
    memberType?: ProjectMemberType;
    user?: ProjectDetailMemberUser | null;
    users?: ProjectDetailMemberUser[];
}

export interface ProjectDetail {
    id: string;
    projectKey: string;
    projectNo?: string;
    projectCode?: string;
    name: string;
    description?: string;
    background?: string;
    scope?: string;
    includeScope?: string;
    excludeScope?: string;
    businessGoal?: string;
    positioning?: string;
    benefitAchievement?: string;
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
    businessName?: string;
    spaceId?: string;
    spaceName?: string;
    owner_user_id?: string;
    owner?: ProjectDetailOwner;
    owners?: ProjectDetailOwner[];
    projectType?: string;
    projectSource?: string;
    implementationStatus?: string;
    fiscalQuarter?: string;
    status: string;
    priority?: string;
    projectLevel?: string;
    healthStatus?: string;
    progressDescription?: string;
    milestone?: string;
    knowledgeBaseId?: string;
    progress?: string;
    plannedDeliveryDate?: number | null;
    plannedClosedDate?: number | null;
    approvalDate?: number | null;
    closedDate?: number | null;
    projectClosed?: boolean;
    effort?: ProjectEffort;
    members?: ProjectDetailMemberRole[];
    requirementCount?: number;
    relatedProjectIds?: string[];
    relatedProjects?: ProjectRelatedProject[];
    tags?: WorkItemTag[];
    createdAt: number;
    updatedAt: number;
}

export async function fetchProjectDetail(id: string) {
    const { data } = await request.get<ProjectDetail>(`/api/projects/${id}`);
    return {
        ...data,
        // 详情响应是权威快照：字段缺失或空字符串都应清掉前端缓存中的历史发起业务线。
        businessId: data.businessId?.trim() || undefined,
    };
}

export function useProjectDetailQuery(id: string | null, options?: { enabled?: boolean }) {
    return useQuery({
        queryKey: ['project-detail', id],
        queryFn: () => fetchProjectDetail(String(id)),
        enabled: !!id && (options?.enabled ?? true),
    });
}

export interface CreateProjectMember {
    roleKey: string;
    memberType: ProjectMemberType;
    users: string[];
}

export type ProjectMemberType = 'OWNER' | 'PARTICIPANT' | 'WATCHER';

export interface CreateProjectInput {
    name: string;
    description?: string;
    status?: string;
    spaceId?: string;
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
    ownerUserId?: string[];
    projectSource?: string;
    background?: string;
    includeScope?: string;
    excludeScope?: string;
    businessGoal?: string;
    positioning?: string;
    benefitAchievement?: string;
    projectType?: string;
    priority?: string;
    projectLevel?: string;
    healthStatus?: string;
    progressDescription?: string;
    milestone?: string;
    relatedProjectIds?: string[];
    tags?: string[];
    plannedDeliveryDate?: number;
    plannedClosedDate?: number;
    approvalDate?: number;
    members?: CreateProjectMember[];
    knowledgeBaseId?: string;
}

export interface ProjectsResponse {
    list: Project[];
}

export interface ProjectSummaryResponse {
    totalProjects: number;
    participantCount: number;
    completedProjects: number;
    myParticipatedProjects: number;
}

export type ProjectsView = 'all' | 'created' | 'participating' | 'watching';

export interface ProjectsQuery {
    spaceId?: string;
    view?: ProjectsView;
    status?: string;
    healthStatus?: string;
    projectLevel?: string;
    sortField?: 'projectLevel' | 'healthStatus' | 'status' | 'updatedAt';
    sortOrder?: 'asc' | 'desc';
}

export interface RequirementTemplateOption {
    id: string;
    name: string;
    templateKey?: string;
    version?: number;
    isDefault?: boolean;
}

export interface RequirementTemplateOptionsResponse {
    regularTemplateId?: string;
    list: RequirementTemplateOption[];
}

export function useProjectsQuery(
    query?: string | ProjectsQuery,
    options?: Omit<UseQueryOptions<ProjectsResponse>, 'queryKey' | 'queryFn'>,
) {
    const normalizedQuery: ProjectsQuery = typeof query === 'string' ? { spaceId: query } : query ?? {};
    return useQuery({
        queryKey: [
            'projects',
            normalizedQuery.spaceId,
            normalizedQuery.view,
            normalizedQuery.status,
            normalizedQuery.healthStatus,
            normalizedQuery.projectLevel,
            normalizedQuery.sortField,
            normalizedQuery.sortOrder,
        ],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (normalizedQuery.spaceId) sp.set('spaceId', normalizedQuery.spaceId);
            if (normalizedQuery.view) sp.set('view', normalizedQuery.view);
            if (normalizedQuery.status) sp.set('status', normalizedQuery.status);
            if (normalizedQuery.healthStatus) sp.set('healthStatus', normalizedQuery.healthStatus);
            if (normalizedQuery.projectLevel) sp.set('projectLevel', normalizedQuery.projectLevel);
            if (normalizedQuery.sortField) sp.set('sortField', normalizedQuery.sortField);
            if (normalizedQuery.sortOrder) sp.set('sortOrder', normalizedQuery.sortOrder);
            const { data } = await request.get<ProjectsResponse>(`/api/projects?${sp.toString()}`);
            return data;
        },
        ...options,
        enabled: options?.enabled ?? true,
    });
}

export async function fetchProjectRelatedProjects(projectId: string): Promise<ProjectsResponse> {
    const { data } = await request.get<ProjectsResponse>(`/api/projects/${projectId}/related-projects`);
    return data;
}

export function useProjectRelatedProjectsQuery(projectId: string | null, options?: { enabled?: boolean }) {
    return useQuery({
        queryKey: ['project-related-projects', projectId],
        queryFn: () => fetchProjectRelatedProjects(String(projectId)),
        enabled: Boolean(projectId) && (options?.enabled ?? true),
    });
}

export function useProjectSummaryQuery(spaceId?: string, options?: Omit<UseQueryOptions<ProjectSummaryResponse>, 'queryKey' | 'queryFn'>) {
    return useQuery({
        queryKey: ['projects-summary', spaceId],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (spaceId) sp.set('spaceId', spaceId);
            const qs = sp.toString();
            const { data } = await request.get<ProjectSummaryResponse>(qs ? `/api/projects/summary?${qs}` : '/api/projects/summary');
            return data;
        },
        ...options,
        enabled: Boolean(spaceId) && (options?.enabled ?? true),
    });
}

export function useCreateProjectMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (body: CreateProjectInput) => {
            const { data } = await request.post<Project>('/api/projects', body);
            return data;
        },
        onSuccess: async () => {
            // 使用宽 key ['projects'] 触发 partial match,避免 ['projects', undefined]
            // 形式的列表缓存漏刷新(参见 useProjectsQuery 的 queryKey)。
            await qc.invalidateQueries({ queryKey: ['projects'] });
        },
    });
}

export interface DeleteProjectInput {
    id: string;
    spaceId?: string;
}

export function useDeleteProjectMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ id }: DeleteProjectInput) => {
            await request.delete(`/api/projects/${id}`);
        },
        onSuccess: async (_data, { id }) => {
            // 关联项 Tab 仍挂载时，不能重拉已删除项目的 related-projects，否则接口返回 404。
            await syncQueriesAfterProjectDelete(qc, id);
        },
    });
}

export function useUpdateProjectMembersMutation(projectId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (body: ProjectMemberMutationInput) => {
            const { data } = await request.patch(`/api/projects/${projectId}/members`, body);
            return data;
        },
        onSuccess: () => {
            qc.invalidateQueries({ queryKey: ['project-detail', projectId] });
            qc.invalidateQueries({ queryKey: ['project-members', projectId] });
        },
    });
}

export interface ProjectMembersResponse {
    members: ProjectDetailMemberRole[];
    total: number;
    page: number;
    pageSize: number;
}

export interface ProjectMembersCollection {
    members: ProjectDetailMemberRole[];
    total: number;
}

export interface ProjectMemberMutationInput {
    roleKey?: string;
    memberType: ProjectMemberType;
    users: string[];
    action?: 'replace' | 'delete';
}

export function useProjectMembersQuery(
    projectId?: string | null,
    memberType?: ProjectMemberType,
    options?: Omit<UseQueryOptions<ProjectMembersCollection>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: ['project-members', projectId, memberType],
        queryFn: () => fetchAllProjectMemberPages(async (page, pageSize) => {
            const sp = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
            if (memberType) sp.set('memberType', memberType);
            const { data } = await request.get<ProjectMembersResponse>(
                `/api/projects/${projectId}/members?${sp.toString()}`,
            );
            return data;
        }),
        ...options,
        enabled: Boolean(projectId) && (options?.enabled ?? true),
    });
}

export function usePatchProjectMemberMutation(projectId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (body: ProjectMemberMutationInput) => {
            const { data } = await request.patch<ProjectDetailMemberRole>(`/api/projects/${projectId}/members`, body);
            return data;
        },
        onSuccess: async (patchedGroup, input) => {
            qc.setQueriesData<ProjectMembersCollection>({ queryKey: ['project-members', projectId] }, (current) => (
                current
                    ? { ...current, members: mergePatchedProjectMemberGroup(current.members, patchedGroup, input) }
                    : current
            ));
            qc.setQueryData<Project>(['project-detail', projectId], (current) => (
                current
                    ? { ...current, members: mergePatchedProjectMemberGroup(current.members, patchedGroup, input) }
                    : current
            ));
            await Promise.all([
                qc.invalidateQueries({ queryKey: ['project-detail', projectId] }),
                qc.invalidateQueries({ queryKey: ['project-members', projectId] }),
                qc.invalidateQueries({ queryKey: ['projects'] }),
            ]);
        },
        // The member write may have succeeded before a downstream Nexus error.
        // Re-read the authoritative state without suppressing the original error.
        onError: async () => {
            await Promise.all([
                qc.invalidateQueries({ queryKey: ['project-detail', projectId] }),
                qc.invalidateQueries({ queryKey: ['project-members', projectId] }),
                qc.invalidateQueries({ queryKey: ['projects'] }),
            ]);
        },
    });
}

export function usePatchProjectMutation(id: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (patch: Partial<Project>) => {
            const { data } = await request.patch<Project>(`/api/projects/${id}`, patch);
            return data;
        },
        onSuccess: (_data, patch) => {
            qc.invalidateQueries({ queryKey: ['projects'] });
            qc.invalidateQueries({ queryKey: ['project-detail', id] });
            qc.invalidateQueries({ queryKey: ['project-related-projects', id] });
            if (patch.businessIds !== undefined || patch.businessId !== undefined || patch.leadBusinessId !== undefined) {
                void qc.invalidateQueries({ queryKey: ['project-collaboration', id] });
            }
        },
    });
}

export interface RequirementNodeSchedule {
    requirementNodeId: string;
    nodeTitle: string;
    plannedStartAt?: string;
    plannedEndAt?: string;
}

export interface RequirementNodeSchedulesResponse {
    items: RequirementNodeSchedule[];
}

export interface ProjectScheduleNode {
    nodeId: string;
    nodeTitle: string;
    plannedStartAt?: string | null;
    plannedEndAt?: string | null;
}

export interface ProjectScheduleRequirement {
    id: string;
    title: string;
    plannedStartAt?: string | null;
    plannedEndAt?: string | null;
    nodeSchedules: ProjectScheduleNode[];
}

export interface ProjectScheduleResponse {
    requirements: ProjectScheduleRequirement[];
}

export function useRequirementNodeSchedulesQuery(
    requirementId?: string | null,
    options?: Omit<UseQueryOptions<RequirementNodeSchedulesResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: ['requirement-node-schedules', requirementId],
        queryFn: async () => {
            const { data } = await request.get<RequirementNodeSchedulesResponse>(
                `/api/requirements/${requirementId}/node-schedules`,
            );
            return data;
        },
        // C-1（REQ-3774）：协作型数据逐个打开聚焦刷新。
        // 全局默认仍是 refetchOnWindowFocus:false，不在这里翻全局开关——
        // 那会让每一个 query 都在切回标签页时重打一遍，代价远大于收益。
        // 这一条是止血：真正的外部变更感知走 SSE（C-3），探针（C-2）兜底；
        // 三档都在，用户切走再切回来这个最常见的场景不必等 30 秒。
        refetchOnWindowFocus: true,
        ...options,
        enabled: Boolean(requirementId) && (options?.enabled ?? true),
    });
}

export function useProjectScheduleQuery(
    projectId?: string | null,
    options?: Omit<UseQueryOptions<ProjectScheduleResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: ['project-schedule-requirements', projectId],
        queryFn: async () => {
            const { data } = await request.get<ProjectScheduleResponse>(`/api/projects/${projectId}/schedule`);
            return data;
        },
        ...options,
        enabled: Boolean(projectId) && (options?.enabled ?? true),
    });
}

export function useExportProjectMaterialsMutation(projectId?: string) {
    return useMutation({
        mutationFn: async () => {
            if (!projectId) throw new Error('projectId is required');
            const { data, headers } = await request.get<Blob>(
                `/api/projects/${projectId}/materials-export`,
                { responseType: 'blob' },
            );
            const fileName = parseContentDispositionFilename(
                String(headers?.['content-disposition'] ?? ''),
            ) || `${projectId}-materials.zip`;
            const url = URL.createObjectURL(data);
            const a = document.createElement('a');
            a.href = url;
            a.download = fileName;
            a.style.display = 'none';
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
            URL.revokeObjectURL(url);
            return data;
        },
    });
}

// 解析 RFC 6266 / RFC 5987 的 Content-Disposition 文件名。
// 优先取 filename*=UTF-8''<url-encoded>（中文等非 ASCII 名字），
// 否则回落到 filename="..." 或 filename=...。
export function parseContentDispositionFilename(disposition: string): string {
    if (!disposition) return '';
    // filename*=UTF-8''<percent-encoded>  (RFC 5987)
    const extMatch = /filename\*\s*=\s*([^']+)''([^;]+)/i.exec(disposition);
    if (extMatch) {
        const charset = extMatch[1].trim().toLowerCase();
        if (charset === 'utf-8' || charset === '') {
            try {
                return decodeURIComponent(extMatch[2]);
            } catch {
                /* fall through to plain filename */
            }
        }
    }
    // filename="..." or filename=...
    const inlineMatch = /filename\s*=\s*"?([^";]+)"?/i.exec(disposition);
    return inlineMatch?.[1]?.trim() ?? '';
}

export function useRequirementTemplateOptionsQuery(
    status: 'DRAFT' | 'PUBLISHED' | 'ARCHIVED' = 'PUBLISHED',
    selectable?: boolean,
) {
    return useQuery({
        queryKey: ['requirement-template-options', status, selectable],
        queryFn: async () => {
            const sp = new URLSearchParams();
            sp.set('status', status);
            if (selectable) sp.set('selectable', 'true');
            const { data } = await request.get<RequirementTemplateOptionsResponse>(
                `/api/requirement-templates/options?${sp.toString()}`,
            );
            return data;
        },
    });
}

/** 与 `GET /api/users`（Lifecycle 用户列表）契约对齐 */
export interface LifecycleUserRole {
    roleId: string;
    roleKey: string;
}

export interface LifecycleUser {
    id: string;
    userId?: string;
    userKey: string;
    username: string;
    avatarUrl?: string;
    department?: string;
    status: string;
    roles: LifecycleUserRole[];
    createdAt: number;
    updatedAt: number;
}

export interface LifecycleUsersResponse {
    list: LifecycleUser[];
    /** 命中总数（分页与非分页均有） */
    total: number;
    page?: number;
    pageSize?: number;
}

/** `GET /api/users` 查询参数（见产品文档 3.2） */
export interface UsersListQuery {
    status?: string;
    roleId?: string;
    roleKey?: string;
    keyword?: string;
    spaceId?: string;
    type?: 'has_scheduled' | string;
    startDate?: string;
    endDate?: string;
    page?: number;
    pageSize?: number;
}

const ALL_USERS_QUERY_STALE_TIME_MS = 5 * 60_000;
const ALL_USERS_QUERY_GC_TIME_MS = 10 * 60_000;
const ALL_USERS_PAGE_CONCURRENCY = 5;

function appendUsersListSearchParams(sp: URLSearchParams, q?: UsersListQuery) {
    if (!q) return;
    if (q.status !== undefined && q.status !== '') sp.set('status', q.status);
    if (q.roleId !== undefined && q.roleId !== '') sp.set('roleId', q.roleId);
    if (q.roleKey !== undefined && q.roleKey !== '') sp.set('roleKey', q.roleKey);
    if (q.keyword !== undefined && q.keyword !== '') sp.set('keyword', q.keyword);
    if (q.spaceId !== undefined && q.spaceId !== '') sp.set('spaceId', q.spaceId);
    if (q.type !== undefined && q.type !== '') sp.set('type', q.type);
    if (q.startDate !== undefined && q.startDate !== '') sp.set('startDate', q.startDate);
    if (q.endDate !== undefined && q.endDate !== '') sp.set('endDate', q.endDate);
    if (q.page !== undefined) sp.set('page', String(q.page));
    if (q.pageSize !== undefined) sp.set('pageSize', String(q.pageSize));
}

export async function fetchUsersList(query?: UsersListQuery): Promise<LifecycleUsersResponse> {
    const sp = new URLSearchParams();
    appendUsersListSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<LifecycleUsersResponse>(qs ? `/api/users?${qs}` : '/api/users');
    const list = (data.list ?? []).map((u) => ({
        ...u,
        roles: u.roles ?? [],
    }));
    return {
        list,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

/** Reads every page from `GET /api/users`; callers receive a complete, deduplicated user list. */
export async function fetchAllUsersList(query: Omit<UsersListQuery, 'page'> = {}): Promise<LifecycleUser[]> {
    const pageSize = Math.max(1, query.pageSize ?? 20);
    const usersByID = new Map<string, LifecycleUser>();

    const firstPage = await fetchUsersList({ ...query, page: 1, pageSize });
    const appendUsers = (response: LifecycleUsersResponse) => {
        for (const user of response.list) {
            usersByID.set(user.id, user);
        }
    };
    appendUsers(firstPage);
    if (firstPage.list.length === 0 || usersByID.size >= firstPage.total) {
        return [...usersByID.values()];
    }

    const effectivePageSize = firstPage.pageSize && firstPage.pageSize > 0 ? firstPage.pageSize : pageSize;
    const pageCount = Math.ceil(firstPage.total / effectivePageSize);
    for (let nextPage = 2; nextPage <= pageCount; nextPage += ALL_USERS_PAGE_CONCURRENCY) {
        const batchSize = Math.min(ALL_USERS_PAGE_CONCURRENCY, pageCount - nextPage + 1);
        const pages = await Promise.all(Array.from({ length: batchSize }, (_, index) =>
            fetchUsersList({ ...query, page: nextPage + index, pageSize }),
        ));
        for (const response of pages) appendUsers(response);
    }
    return [...usersByID.values()];
}

function usersListQueryKey(query?: UsersListQuery) {
    return [
        'users',
        query?.status,
        query?.roleId,
        query?.roleKey,
        query?.keyword,
        query?.spaceId,
        query?.type,
        query?.startDate,
        query?.endDate,
        query?.page,
        query?.pageSize,
    ] as const;
}

export function useUsersQuery(
    query?: UsersListQuery,
    options?: Omit<UseQueryOptions<LifecycleUsersResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: usersListQueryKey(query),
        queryFn: () => fetchUsersList(query),
        ...options,
    });
}

export function useAllUsersQuery(
    query: Omit<UsersListQuery, 'page'> = {},
    options?: Omit<UseQueryOptions<LifecycleUser[]>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: [...usersListQueryKey(query), 'all'],
        queryFn: () => fetchAllUsersList(query),
        staleTime: ALL_USERS_QUERY_STALE_TIME_MS,
        gcTime: ALL_USERS_QUERY_GC_TIME_MS,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        ...options,
    });
}

export function useRequirementQuery(id: string | undefined, options?: { staleTime?: number; refetchOnWindowFocus?: boolean; retry?: false; skipErrorToast?: boolean }) {
    const blocked = useBlockRequirementRead(id);
    const query = useQuery({
        queryKey: ['requirement', id],
        queryFn: async ({ signal }) => {
            const { data } = await request.get<Requirement>(`/api/requirements/${id}`, { signal, skipErrorToast: options?.skipErrorToast });
            return normalizeRequirementDetail(data as Requirement & { members?: RequirementMemberRole[]; participants?: RoleParticipants });
        },
        enabled: Boolean(id) && !blocked,
        ...(options ? { staleTime: options.staleTime, refetchOnWindowFocus: options.refetchOnWindowFocus, retry: options.retry } : {}),
    });
    const status = (query.error as { status?: number; response?: { status?: number } } | null)?.status
        ?? (query.error as { response?: { status?: number } } | null)?.response?.status;
    // Refetch errors retain cached data. Denials must enter the caller's
    // restricted-report or unavailable surface instead of showing old detail.
    return { ...query, data: status === 403 || status === 404 ? undefined : query.data };
}

function normalizeRequirementDetail(
    requirement: Requirement & { members?: RequirementMemberRole[]; participants?: RoleParticipants },
): Requirement {
    const participants = requirement.participants && typeof requirement.participants === 'object'
        ? requirement.participants
        : membersToParticipants(requirement.members);
    return {
        ...requirement,
        participants,
        relatedRequirements: requirement.relatedRequirements ?? [],
        cards: mergeRequirementPhaseCards(requirement.cards ?? {}, requirement.phases),
    };
}

type RequirementPhaseCardPayload = NonNullable<NonNullable<Requirement['phases']>[number]['cards']>[number];

function getRequirementPhaseCardId(card: RequirementPhaseCardPayload): string {
    return String(card.cardId || card.id || card.nodeCode || '').trim();
}

function mergeRequirementPhaseCards(
    cards: Requirement['cards'],
    phases: Requirement['phases'],
): Requirement['cards'] {
    const nextCards: Requirement['cards'] = { ...(cards ?? {}) };
    for (const phase of phases ?? []) {
        for (const phaseCard of phase.cards ?? []) {
            const cardId = getRequirementPhaseCardId(phaseCard);
            if (!cardId) continue;
            const existing = nextCards[cardId];
            nextCards[cardId] = {
                ...phaseCard,
                ...(existing ?? {}),
                // T34：cards{} 里是裸的 DB 状态，phases[].cards 里才带后端算好的自动激活态。
                // existing 后置展开会把它盖回去，导致进度条永远高亮不到当前节点，所以 status 单独取。
                status: phaseCard.status || existing?.status,
                title: existing?.title || phaseCard.title,
                series: existing?.series || phaseCard.series,
                phaseCode: existing?.phaseCode || phaseCard.phaseCode || phase.phaseCode,
                phaseName: existing?.phaseName || phaseCard.phaseName || phase.phaseName,
                phaseOrder: existing?.phaseOrder ?? phase.phaseOrder,
                sortOrder: existing?.sortOrder ?? phaseCard.sortOrder,
                canSkip: existing?.canSkip ?? phaseCard.canSkip,
                roleKey: existing?.roleKey || phaseCard.roleKey,
                roles: existing?.roles ?? phaseCard.roles,
            };
        }
    }
    return nextCards;
}

function membersToParticipants(members?: RequirementMemberRole[]): RoleParticipants {
    const normalized: RoleParticipants = {
        PM: [],
        PD: [],
        UI: [],
        DEV: [],
        QC: [],
    };
    for (const group of members ?? []) {
        const roleKey = (group.roleKey ?? '').trim();
        if (!roleKey) continue;
        const usernames = (group.users ?? [])
            .map((user) => user.username || user.userKey || user.userId)
            .filter((name): name is string => Boolean(name));
        normalized[roleKey] = usernames;
    }
    return normalized;
}

export function useRequirementDocumentsQuery(id: string | undefined) {
    return useQuery({
        queryKey: ['requirement', id, 'documents'],
        queryFn: async () => {
            const { data } = await request.get<RequirementDocumentPhase[]>(`/api/requirements/${id}/documents`);
            return data;
        },
        enabled: Boolean(id),
    });
}

export interface RequirementArtifactContent {
    artifactId?: string;
    taskId?: string;
    fileName?: string;
    format?: string;
    mimeType?: string;
    sizeBytes?: number;
    encoding?: string;
    title?: string;
    content: string;
}

export interface PatchRequirementArtifactInput {
    artifactId: string;
    content: string;
    format?: 'markdown' | 'html' | 'text' | string;
    title?: string;
    cardId?: string;
}

export interface PatchRequirementArtifactResponse {
    artifact_id: string;
    file_name: string;
    format: string;
    mime_type: string;
    size_bytes: number;
    checksum_sha256?: string;
    updated_at: number;
}

export interface UploadRequirementArtifactInput {
    localArtifactId?: string;
    file: File;
    nodeId?: string;
    title?: string;
    format?: string;
    artifactId?: string;
    workdir?: string;
    inputMaterials?: Array<{ path: string; body: string }>;
    cardId?: string;
    /** 关联 work_item id（八期方案：执行页改造） */
    workItemId?: string;
    /** 产物类型：WORK_ITEM_INPUT 任务输入 / DRAFT 历史草稿 / FINAL 最终产物（默认 FINAL） */
    artifactType?: RequirementArtifactType;
}

export interface UploadRequirementArtifactResponse {
    artifact_id?: string;
    storage_object_id?: string;
    object_key?: string;
    file_name: string;
    format: string;
    mime_type: string;
    size_bytes: number;
    checksum_sha256?: string;
    artifact_type?: RequirementArtifactType | string;
    referenced_artifacts?: unknown[];
    ref_replace_note?: string;
}

export async function fetchRequirementArtifactContent(
    requirementId: string,
    artifactId: string,
): Promise<RequirementArtifactContent> {
    const { data } = await request.get<RequirementArtifactContent>(
        `/api/requirements/${requirementId}/artifacts/${artifactId}/content`,
        { skipErrorToast: true },
    );
    return data;
}

/** 命令式拉取产物列表——给 TaskManagementPanel「完成任务」二次确认弹窗这种一次性场景用 */
export async function fetchRequirementArtifacts(
    requirementId: string,
    params: { workItemId?: string; artifactType?: RequirementArtifactType } = {},
): Promise<RequirementArtifactsListResponse> {
    const sp = new URLSearchParams();
    const workItemId = params.workItemId?.trim();
    if (workItemId) sp.set('work_item_id', workItemId);
    if (params.artifactType) sp.set('artifact_type', params.artifactType);
    const qs = sp.toString();
    const url = `/api/requirements/${requirementId}/artifacts${qs ? `?${qs}` : ''}`;
    const { data } = await request.get<RequirementArtifactsListResponse>(url);
    return data;
}

export function usePatchRequirementArtifactMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({
            artifactId,
            content,
            format,
            title,
        }: PatchRequirementArtifactInput) => {
            const { data } = await request.patch<PatchRequirementArtifactResponse>(
                `/api/requirements/${reqId}/artifacts/${artifactId}`,
                { content, format: format || 'markdown', title },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (_data, variables) => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            if (variables.cardId) {
                void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
            } else {
                void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card'] });
            }
        },
    });
}

export function useUploadRequirementArtifactMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({
            localArtifactId,
            file,
            nodeId,
            title,
            format,
            artifactId,
            workdir,
            inputMaterials,
            workItemId,
            artifactType,
        }: UploadRequirementArtifactInput) => {
            const form = new FormData();
            form.append('file', file, file.name);
            if (nodeId) form.append('node_id', nodeId);
            if (localArtifactId) form.append('local_artifact_id', localArtifactId);
            if (title) form.append('title', title);
            if (format) form.append('format', format);
            if (artifactId) form.append('artifact_id', artifactId);
            if (workdir) form.append('workdir', workdir);
            if (inputMaterials?.length) form.append('input_materials', JSON.stringify(inputMaterials));
            if (workItemId) form.append('work_item_id', workItemId);
            if (artifactType) form.append('artifact_type', artifactType);
            const { data } = await request.post<UploadRequirementArtifactResponse>(
                `/api/requirements/${reqId}/artifacts`,
                form,
                {
                    skipErrorToast: true,
                    timeout: 120_000,
                    transformRequest: [
                        (body, headers) => {
                            if (body instanceof FormData) {
                                delete headers['Content-Type'];
                            }
                            return body;
                        },
                    ],
                },
            );
            return data;
        },
        onSuccess: (_data, variables) => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            if (variables.cardId) {
                void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
            } else {
                void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card'] });
            }
        },
    });
}

/** GET /api/requirements/:reqId/artifacts
 *  按 work-item / artifact_type 拉取 artifact 列表；八期执行页的「我的历史产出」数据源。
 *  - 指定 workItemId：返回该 work-item 下的 artifact
 *  - 指定 artifactType：按类型过滤（WORK_ITEM_INPUT / DRAFT / FINAL）
 *  - 不传 artifactType：后端返回全部类型；文档板块需在前端排除 WORK_ITEM_INPUT */
export interface RequirementArtifactItem {
    id?: string;
    artifactId?: string;
    taskId?: string;
    workItemId?: string;
    artifact_type?: RequirementArtifactType | string;
    artifact_kind?: RequirementArtifactKind | string;
    source_url?: string;
    name: string;
    body?: string;
    fileName?: string;
    format?: string;
    mimeType?: string;
    sizeBytes?: number;
    previewSource?: 'task-result' | 'document';
    producer?: CardDetailAssignee | null;
    canCurrentUserEditTitle?: boolean;
    createdAt?: number;
    updatedAt?: number;
}

export interface CreateRequirementArtifactLinkInput {
    nodeId?: string;
    workItemId?: string;
    artifactType: Exclude<RequirementArtifactType, 'DRAFT'>;
    title?: string;
    url: string;
}

export async function resolveLarkDocumentTitle(url: string, signal?: AbortSignal): Promise<{ title: string }> {
    const { data } = await request.post<{ title: string }>('/api/lark/documents/resolve', { url }, { signal, skipErrorToast: true });
    return data;
}

export function useCreateRequirementArtifactLinkMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ nodeId, workItemId, artifactType, title, url }: CreateRequirementArtifactLinkInput) => {
            const { data } = await request.post<RequirementArtifactItem>(
                `/api/requirements/${reqId}/artifacts/links`,
                {
                    node_id: nodeId,
                    work_item_id: workItemId,
                    artifact_type: artifactType,
                    title,
                    url,
                },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card'] });
        },
    });
}

export interface RequirementArtifactsListResponse {
    canUpload?: boolean;
    artifacts: RequirementArtifactItem[];
}

export function useRequirementArtifactsQuery(
    reqId: string,
    params: { workItemId?: string; artifactType?: RequirementArtifactType; scope?: 'requirement' },
    options?: { enabled?: boolean },
) {
    const workItemId = params.workItemId?.trim() || '';
    const artifactType = params.artifactType ?? '';
    const scope = params.scope ?? '';
    const blocked = useBlockRequirementRead(reqId);
    return useQuery({
        queryKey: ['requirement', reqId, 'artifacts', { workItemId, artifactType, scope }],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (workItemId) sp.set('work_item_id', workItemId);
            if (artifactType) sp.set('artifact_type', artifactType);
            if (scope) sp.set('scope', scope);
            const qs = sp.toString();
            const url = `/api/requirements/${reqId}/artifacts${qs ? `?${qs}` : ''}`;
            const { data } = await request.get<RequirementArtifactsListResponse>(url);
            return data;
        },
        enabled: Boolean(reqId) && (options?.enabled ?? true) && !blocked,
        staleTime: 10_000,
        // C-1（REQ-3774）：协作型数据逐个打开聚焦刷新。
        // 全局默认仍是 refetchOnWindowFocus:false，不在这里翻全局开关——
        // 那会让每一个 query 都在切回标签页时重打一遍，代价远大于收益。
        // 这一条是止血：真正的外部变更感知走 SSE（C-3），探针（C-2）兜底；
        // 三档都在，用户切走再切回来这个最常见的场景不必等 30 秒。
        refetchOnWindowFocus: true,
    });
}

/** POST /api/requirements/:reqId/artifacts/:artifactId/finalization
 *  将指定 artifact 标记为该 work-item / node 下的最终稿；同 work-item 允许多个 FINAL 并存。 */
export function useFinalizeRequirementArtifactMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ artifactId, cardId: _cardId }: { artifactId: string; cardId?: string }) => {
            const { data } = await request.post<{
                artifact_id: string;
                file_name: string;
                format: string;
                mime_type: string;
                size_bytes: number;
                artifact_type: string;
                updated_at: number;
            }>(`/api/requirements/${reqId}/artifacts/${artifactId}/finalization`, undefined, {
                skipErrorToast: true,
            });
            return data;
        },
        onSuccess: (_data, variables) => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            if (variables.cardId) {
                void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
            } else {
                void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card'] });
            }
        },
    });
}

export function useDeleteRequirementDocumentMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (documentId: string) => {
            const { data } = await request.delete(`/api/requirements/${reqId}/documents/${documentId}`);
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card'] });
        },
    });
}

export function useDeleteRequirementArtifactMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (artifactId: string) => {
            const { data } = await request.delete(`/api/requirements/${reqId}/artifacts/${artifactId}`);
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card'] });
        },
    });
}

export interface CreateRequirementInput {
    competitorMonitorSource?: { deliveryId: string; itemId: string };

    regionalInfo?: Requirement['regionalInfo'];
    infoReviewSites?: string[];
    title: string;
    description: string;
    projectId: string;
    spaceId?: string;
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
    iterationId?: string;
    templateId: string;
    priority: Priority;
    needsTranslation?: boolean;
    owner_user_id?: string;
    creatorId: string;
    creatorName?: string;
    actualProposer: string | null;
    expectedGoLive: string | null;
    requiresTranslation: boolean;
    members?: Array<{
        roleKey?: string;
        memberType?: ProjectMemberType;
        users: string[];
    }>;
    relatedRequirementIds?: string[];
    feedbackId?: string;
}

export interface RequirementMemberInput {
    roleKey?: string;
    memberType: ProjectMemberType;
    users: string[];
}

export async function addRequirementMembers(requirementId: string, body: RequirementMemberInput) {
    const { data } = await request.post(`/api/requirements/${requirementId}/members`, body);
    return data;
}

export async function deleteRequirementMember(
    requirementId: string,
    input: { userId: string; memberType: ProjectMemberType; roleKey: string },
) {
    const { data } = await request.delete(`/api/requirements/${requirementId}/members/${input.userId}`, {
        params: {
            member_type: input.memberType,
            roleKey: input.roleKey,
        },
    });
    return data;
}

export function useCreateRequirementMutation(options?: { skipErrorToast?: boolean }) {
    const qc = useQueryClient();
    const feedbackAttempts = useRef(new Map<string, string>());
    return useMutation({
        mutationFn: async (body: CreateRequirementInput) => {
            try {
                // A failed request may have committed on the server. Keep its key
                // for the same payload until creation is known to have succeeded.
                const payload = body.feedbackId ? JSON.stringify(body) : undefined;
                const scope = body.feedbackId
                    ? feedbackRequirementAttemptScope(useCurrentUserStore.getState().user?.userId ?? '', body.feedbackId)
                    : undefined;
                const localKey = scope && payload ? `${scope}:${payload}` : undefined;
                let key: string | undefined;
                if (scope && payload && localKey) {
                    const pending = readFeedbackRequirementAttempts(scope);
                    key = feedbackAttempts.current.get(localKey) ?? pending[payload] ?? createRuntimeUuid();
                    feedbackAttempts.current.set(localKey, key);
                    pending[payload] = key;
                    writeFeedbackRequirementAttempts(scope, pending);
                }
                const { data } = await request.post<Requirement>('/api/requirements', body,
                    key ? { ...options, headers: { 'Idempotency-Key': key } } : options);
                if (scope && payload && localKey) {
                    feedbackAttempts.current.delete(localKey);
                    const pending = readFeedbackRequirementAttempts(scope);
                    if (pending[payload] === key) delete pending[payload];
                    writeFeedbackRequirementAttempts(scope, pending);
                }
                analytics.track(REQUIREMENT_EVENTS.CREATE_RESULT, { result: 'success', requirement_id: data.id, space_id: body.spaceId, project_id: body.projectId });
                return data;
            } catch (error) {
                analytics.track(REQUIREMENT_EVENTS.CREATE_RESULT, { result: 'fail', space_id: body.spaceId, project_id: body.projectId, error_code: analyticsErrorCode(error) });
                throw error;
            }
        },
        onSuccess: (created) => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement'] });
            scheduleActivityTimelineRefresh(qc, 'requirement', created.id);
        },
    });
}

export interface RecentRequirementLeadBusinessResponse {
    leadBusinessId?: string;
    projectId?: string;
    projectName?: string;
}

/**
 * 「最近使用」的业务线 / 项目，只用于新建需求表单的默认值。
 * 复制需求或有草稿可恢复时用不上它，调用方传 enabled: false 直接省掉这次请求。
 */
export function useRecentRequirementSelectionQuery(spaceId?: string, options?: { enabled?: boolean }) {
    const normalizedSpaceId = spaceId?.trim() ?? '';
    return useQuery({
        queryKey: ['user', 'recent-selections', normalizedSpaceId],
        queryFn: async () => {
            const { data } = await request.get<RecentRequirementLeadBusinessResponse>(
                '/api/user/recent-selections',
                { params: normalizedSpaceId ? { spaceId: normalizedSpaceId } : undefined },
            );
            return data;
        },
        enabled: Boolean(normalizedSpaceId) && (options?.enabled ?? true),
        staleTime: 5 * 60_000,
        // 只是「最近使用」的默认值来源，失败就退回无默认值。
        // 默认重试 3 次带指数退避要 7 秒，新建需求表单要等它 settle 才敢落初值。
        retry: false,
    });
}

export function useSearchRequirementsForRelatedQuery(
    keyword: string,
    options?: { enabled?: boolean; excludeId?: string; pageSize?: number; spaceId?: string },
) {
    const trimmedKeyword = keyword.trim();
    return useInfiniteQuery({
        queryKey: ['requirements', 'related-search', 'infinite', trimmedKeyword, options?.excludeId, options?.pageSize, options?.spaceId],
        initialPageParam: 1,
        queryFn: ({ pageParam }) => fetchDashboardRequirements({
            page: pageParam,
            pageSize: options?.pageSize ?? 20,
            title: trimmedKeyword || undefined,
            spaceId: options?.spaceId,
            scope: 'all',
        }),
        getNextPageParam: (lastPage, pages) => {
            const loaded = pages.reduce((count, page) => count + page.list.length, 0);
            const hasMore = lastPage.hasMore ?? loaded < lastPage.total;
            return hasMore && lastPage.list.length > 0 ? (lastPage.page ?? pages.length) + 1 : undefined;
        },
        select: useCallback((data: InfiniteData<RequirementsPageResponse>) => (
            data.pages.flatMap((page) => page.list.filter((item) => item.id !== options?.excludeId))
        ), [options?.excludeId]),
        enabled: options?.enabled ?? Boolean(trimmedKeyword),
        staleTime: 30_000,
    });
}

export interface PatchRequirementInput {
    regionalInfo?: Requirement['regionalInfo'];
    regionalFlowChange?: { control: keyof NonNullable<Requirement['regionalFlow']>; enabled: boolean };
    skipDevelopmentFlow?: boolean;
    regionalSuspended?: boolean;
    title?: string;
    description?: string;
    projectId?: string;
    spaceId?: string;
    businessId?: string;
    leadBusinessId?: string;
    businessIds?: string[];
    iterationId?: string | null;
    templateId?: string;
    priority?: Priority;
    needsTranslation?: boolean;
    infoReviewSites?: string[];
    infoReviewRequirementType?: string;
    infoReviewComplexity?: string;
    infoReviewClientTypes?: string[];
    owner_user_id?: string;
    creatorId?: string;
    creatorName?: string;
    actualProposer?: string | null;
    proposerUserId?: string;
    proposedAt?: number | null;
    functionalModule?: string;
    clientTypes?: string[];
    complexity?: string;
    requirementType?: string;
    requiresTranslation?: boolean;
    expectedGoLive?: string | null;
    securityAcceptanceInfo?: string;
    members?: Array<{
        roleKey: string;
        users: string[];
    }>;
    relatedRequirementIds?: string[];
}

export type RequirementSwitchType = 'PRODUCT' | 'QUICK_OPT';

export interface RequirementTypeSwitchNodeChange {
    nodeId?: string;
    code: string;
    title: string;
    fromStatus?: string;
    toStatus?: string;
    action: 'keep' | 'archive' | 'restore' | 'create';
}

export interface RequirementTypeSwitchTask {
    id?: string;
    title: string;
    status?: string;
    nodeTitle?: string;
    roleKey?: string;
    assigneeId?: string;
    assigneeName?: string;
}

export interface RequirementTypeSwitchPreview {
    currentType: RequirementSwitchType;
    targetType: RequirementSwitchType;
    noop: boolean;
    fromTemplate: { id: string; name: string; type: RequirementSwitchType };
    toTemplate: { id: string; name: string; type: RequirementSwitchType };
    currentNode?: { nodeId: string; title: string };
    targetCurrentNode?: { nodeId: string; title: string };
    reopenTargetCurrent: boolean;
    sourceVersion: string;
    planVersion: string;
    nodes: RequirementTypeSwitchNodeChange[];
    tasks: { archived: RequirementTypeSwitchTask[]; restored: RequirementTypeSwitchTask[]; created: RequirementTypeSwitchTask[] };
    warnings: string[];
}

export interface RequirementTypeSwitchInput {
    targetType: RequirementSwitchType;
    sourceVersion: string;
    planVersion: string;
    idempotencyKey: string;
    reason?: string;
}

/** targetType 省略时由后端切到与当前相反的类型。 */
export async function previewRequirementTypeSwitch(requirementId: string, targetType?: RequirementSwitchType) {
    const { data } = await request.get<RequirementTypeSwitchPreview>(
        `/api/requirements/${encodeURIComponent(requirementId)}/type-switch/preview`,
        { params: targetType ? { targetType } : {}, skipErrorToast: true },
    );
    return data;
}

export async function switchRequirementType(requirementId: string, input: RequirementTypeSwitchInput) {
    const { data } = await request.post<Requirement>(
        `/api/requirements/${encodeURIComponent(requirementId)}/type-switch`, input, { skipErrorToast: true },
    );
    return data;
}

export function useRequirementTypeSwitchPreview(requirementId: string, enabled: boolean, targetType?: RequirementSwitchType) {
    return useQuery({
        queryKey: ['requirement-type-switch-preview', requirementId, targetType ?? 'opposite'],
        queryFn: () => previewRequirementTypeSwitch(requirementId, targetType),
        enabled: enabled && Boolean(requirementId),
        // 30 秒内复用已有结果。到期后保留旧结果并后台刷新，请求成功才替换缓存。
        staleTime: 30_000,
        gcTime: 5 * 60_000,
        refetchInterval: 30_000,
        refetchOnWindowFocus: false,
        retry: false,
    });
}

export function useRequirementTypeSwitchMutation(requirementId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: (input: RequirementTypeSwitchInput) => switchRequirementType(requirementId, input),
        onSuccess: (data) => {
            // 立即用返回值刷新当前 requirement 缓存，保证 currentVisibleNodeCode
            // 在 invalidate+refetch 完成前已可用，选中态/看板节点能及时回退。
            if (data && typeof data === 'object') {
                qc.setQueryData(['requirement', requirementId], data);
            }
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', requirementId] });
            void qc.invalidateQueries({ queryKey: ['requirement-type-switch-preview', requirementId] });
            void qc.invalidateQueries({ queryKey: ['requirement-node-schedules', requirementId] });
            for (const key of [
                'requirement-template', 'work-item', 'work-items', 'workbench', 'workbench-kanban', 'workbench-my-requirements',
                'my-nodes-weekly', 'my-node-calendar', 'schedule-calendar', 'project-schedule-requirements',
            ]) {
                void qc.invalidateQueries({ queryKey: [key] });
            }
            scheduleActivityTimelineRefresh(qc, 'requirement', requirementId);
        },
    });
}

export type RequirementPatchPayload = Partial<Requirement> & Pick<PatchRequirementInput, 'relatedRequirementIds' | 'regionalFlowChange' | 'regionalSuspended' | 'skipDevelopmentFlow'>;

async function syncSavedRequirementSites(client: QueryClient, requirementId: string, sites: string[] | undefined) {
    if (sites === undefined) return;
    const reviews = {
        queryKey: ['requirement-info-review'],
        predicate: (query: { meta?: Record<string, unknown>; state: { data: unknown } }) => {
            const detail = query.state.data as RequirementInfoReviewDetail | undefined;
            return query.meta?.requirementId === requirementId
                || detail?.currentRound?.requirementId === requirementId;
        },
    };
    await Promise.all([
        client.cancelQueries({ queryKey: ['requirement', requirementId], exact: true }),
        client.cancelQueries(reviews),
    ]);
    client.setQueryData<Requirement>(['requirement', requirementId], (current) => (
        current ? { ...current, infoReviewSites: sites } : current
    ));
    client.setQueriesData<RequirementInfoReviewDetail>(reviews, (current) => (
        current ? { ...current, latestSites: sites } : current
    ));
    void client.invalidateQueries(reviews);
}

async function syncSavedRequirementInfoFields(client: QueryClient, requirementId: string, next: Requirement, patch: RequirementPatchPayload) {
    const keys = ['infoReviewRequirementType', 'infoReviewComplexity', 'infoReviewClientTypes'] as const;
    const savedKeys = keys.filter((key) => patch[key] !== undefined && next[key] !== undefined);
    if (savedKeys.length === 0) return;
    const reviews = {
        queryKey: ['requirement-info-review'],
        predicate: (query: { meta?: Record<string, unknown>; state: { data: unknown } }) => {
            const detail = query.state.data as RequirementInfoReviewDetail | undefined;
            return query.meta?.requirementId === requirementId
                || detail?.currentRound?.requirementId === requirementId;
        },
    };
    await Promise.all([
        client.cancelQueries({ queryKey: ['requirement', requirementId], exact: true }),
        client.cancelQueries(reviews),
    ]);
    const saved = Object.fromEntries(savedKeys.map((key) => [key, next[key]]));
    client.setQueryData<Requirement>(['requirement', requirementId], (current) => (
        current ? { ...current, ...saved } : current
    ));
    client.setQueriesData<RequirementInfoReviewDetail>(reviews, (current) => {
        if (!current) return current;
        const latestInfoFields = { requirementType: null, complexity: null, clientTypes: null, ...current.latestInfoFields };
        if (savedKeys.includes('infoReviewRequirementType')) latestInfoFields.requirementType = next.infoReviewRequirementType ?? null;
        if (savedKeys.includes('infoReviewComplexity')) latestInfoFields.complexity = next.infoReviewComplexity ?? null;
        if (savedKeys.includes('infoReviewClientTypes')) latestInfoFields.clientTypes = next.infoReviewClientTypes ?? null;
        return { ...current, latestInfoFields };
    });
    void client.invalidateQueries(reviews);
}

/** skipErrorToast：调用方自行展示失败（如描述乐观保存的右上角状态），不再弹全局 toast；默认 false 保持原行为。 */
export function usePatchRequirementMutation(id: string, options: { skipErrorToast?: boolean } = {}) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (patch: RequirementPatchPayload) => {
            const { data } = options.skipErrorToast
                ? await request.patch<Requirement>(`/api/requirements/${id}`, patch, { skipErrorToast: true })
                : await request.patch<Requirement>(`/api/requirements/${id}`, patch);
            return data;
        },
        onSuccess: async (next, patch) => {
            if (patch.regionalFlowChange || patch.skipDevelopmentFlow !== undefined) {
                const detailKey = ['requirement', id] as const;
                await qc.cancelQueries({ queryKey: detailKey, exact: true });
                const previous = qc.getQueryData<Requirement>(detailKey);
                qc.setQueryData(detailKey, normalizeRequirementDetail(next));
                if (patch.skipDevelopmentFlow !== undefined || previous?.status !== next.status || previous?.statusText !== next.statusText) {
                    invalidateRequirementCollectionQueries(qc);
                }
                if (patch.regionalFlowChange?.enabled || patch.skipDevelopmentFlow !== undefined) {
                    void qc.invalidateQueries({ queryKey: ['work-items'], predicate: ({ queryKey: [, params] }) => (
                        typeof params === 'object' && params !== null && 'requirementId' in params && params.requirementId === id
                        && 'workItemType' in params && params.workItemType === 'requirement'
                    ) });
                }
                void qc.invalidateQueries({ queryKey: [...detailKey, 'card'] });
                void qc.invalidateQueries({ queryKey: ['activity-timeline', 'requirement', id] });
                return;
            }
            await syncSavedRequirementContent(qc, id, {
                ...(typeof patch.title === 'string' ? { title: next.title } : {}),
                ...(typeof patch.description === 'string' ? { description: next.description ?? '' } : {}),
            });
            if (patch.infoReviewSites !== undefined) {
                await syncSavedRequirementSites(qc, id, next.infoReviewSites);
            }
            await syncSavedRequirementInfoFields(qc, id, next, patch);
            // Show saved fields immediately without replacing unrelated cached values.
            await qc.cancelQueries({ queryKey: ['requirement', id], exact: true });
            const saved = Object.fromEntries((Object.keys(patch) as Array<keyof RequirementPatchPayload>)
                .filter((key) => patch[key] !== undefined && key in next && next[key as keyof Requirement] !== undefined)
                .map((key) => [key, next[key as keyof Requirement]]));
            const regionalAction = patch.regionalSuspended !== undefined;
            qc.setQueryData<Requirement>(['requirement', id], current => current ? {
                ...current, ...saved,
                ...(regionalAction ? {
                    status: next.status, statusText: next.statusText, regionalFlow: next.regionalFlow,
                    regionalCurrentNodeCode: next.regionalCurrentNodeCode,
                    cards: next.cards, phases: next.phases,
                } : {}),
            } : current);
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', id] });
            if (patch.regionalSuspended !== undefined || patch.regionalInfo) {
                void qc.invalidateQueries({ queryKey: ['work-items'] });
                void qc.invalidateQueries({ queryKey: ['activity-timeline', 'requirement', id] });
            }
            // 侧栏评审结果会批量回写外审 work-items；刷新任务列表以免左侧仍显示旧结论。
            if (Object.prototype.hasOwnProperty.call(patch, 'reviewResult')) {
                void qc.invalidateQueries({ queryKey: ['work-items'] });
            }
            if (requirementPatchShouldRefreshActivityTimeline(patch)) {
                scheduleActivityTimelineRefresh(qc, 'requirement', id);
            }
        },
    });
}

export function useLinkRequirementsToProjectMutation(projectId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (requirementIds: string[]) => {
            if (requirementIds.length === 0) return [];
            const { data } = await request.patch('/api/requirements/bulk', {
                items: requirementIds.map((requirementId) => ({
                    requirementId,
                    patch: { projectId },
                })),
            });
            return data;
        },
        onSuccess: () => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement'] });
            void qc.invalidateQueries({ queryKey: ['project-detail', projectId] });
            void qc.invalidateQueries({ queryKey: ['project-related-requirements', projectId] });
            void qc.invalidateQueries({ queryKey: ['project-related-requirements-count', projectId] });
            void qc.invalidateQueries({ queryKey: ['project-unassigned-requirements'] });
            void qc.invalidateQueries({ queryKey: ['project-available-requirements', projectId] });
        },
    });
}

export function useDeleteRequirementMutation(onDeleted?: () => void) {
    const qc = useQueryClient();
    return useMutation({
        mutationKey: REQUIREMENT_DELETE_MUTATION_KEY,
        onMutate: (id: string) => qc.cancelQueries({
            predicate: (query) => isDeletedRequirementQuery(query.queryKey, id),
        }),
        mutationFn: async (id: string) => {
            await request.delete(`/api/requirements/${id}`, { skipErrorToast: true });
        },
        onSuccess: async (_data, id) => {
            markRequirementDeleted(qc, id);
            await qc.cancelQueries({ predicate: (query) => isDeletedRequirementQuery(query.queryKey, id) });
            // Close the active detail before removing its cache or refreshing collections.
            onDeleted?.();
            qc.removeQueries({ predicate: (query) => isDeletedRequirementQuery(query.queryKey, id) });
            invalidateRequirementCollectionQueries(qc);
            for (const key of [
                'workbench', 'workbench-kanban', 'work-items', 'my-nodes-weekly', 'dashboard-projects', 'projects', 'projects-summary',
                'project-detail', 'project-related-requirements', 'project-related-requirements-count',
                'project-schedule-requirements', 'project-unassigned-requirements', 'project-available-requirements',
            ]) {
                void qc.invalidateQueries({
                    queryKey: [key],
                    predicate: (query) => !isDeletedRequirementQuery(query.queryKey, id),
                });
            }
        },
    });
}

export function useTerminateRequirementMutation(id: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async () => {
            const { data } = await request.put<Requirement>(`/api/requirements/${id}/terminate`);
            return data;
        },
        onSuccess: () => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', id] });
            scheduleActivityTimelineRefresh(qc, 'requirement', id);
        },
    });
}

export interface TerminateAndCreateRequirementResponse {
    oldRequirementId: string;
    newRequirementId: string;
    newRequirement: Requirement;
}

export function useTerminateAndCreateRequirementMutation(id: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ terminateReason }: { terminateReason: string }) => {
            const { data } = await request.put<TerminateAndCreateRequirementResponse>(
                `/api/requirements/${id}/terminate-and-create`,
                { terminateReason },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (data) => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', id] });
            void qc.invalidateQueries({ queryKey: ['requirement', data.newRequirementId] });
            scheduleActivityTimelineRefresh(qc, 'requirement', id);
            scheduleActivityTimelineRefresh(qc, 'requirement', data.newRequirementId);
        },
    });
}

export function useStartRequirementMutation(id: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async () => {
            const { data } = await request.put<Requirement>(`/api/requirements/${id}/start`);
            return data;
        },
        onSuccess: () => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', id] });
            scheduleActivityTimelineRefresh(qc, 'requirement', id);
        },
    });
}

const TASK_TERMINAL_STATUSES = new Set(['success', 'completed', 'done', 'failed', 'error', 'cancelled', 'stopped']);

export async function fetchCardDetail(reqId: string, cardId: string, options?: { skipErrorToast?: boolean }) {
    const { data } = await request.get<CardDetail>(`/api/requirements/${reqId}/cards/${cardId}`, options);
    return data;
}

export function useCardDetailQuery(
    reqId: string | undefined,
    cardId: string | undefined,
    polling = false,
) {
    return useQuery({
        queryKey: ['requirement', reqId, 'card', cardId],
        // 卡片可能因类型切换被归档（404），全局 toast 会打扰用户——
        // 由组件层自己决定怎么降级展示，不在拦截器里弹。
        queryFn: () => fetchCardDetail(reqId!, cardId!, { skipErrorToast: true }),
        enabled: Boolean(reqId) && Boolean(cardId),
        // 卡片被归档（如类型切换后）返回 404，此时无需重试
        retry: (failureCount, error) => {
            const status = (error as { status?: number })?.status;
            if (status === 404) return false;
            return failureCount < 3;
        },
        refetchInterval: (query) => {
            if (!polling) return false;
            const data = query.state.data as CardDetail | undefined;
            if (!data) return 3000;
            const hasActiveTask = data.tasks.some(
                (task) => !TASK_TERMINAL_STATUSES.has(String(task.status ?? '').trim().toLowerCase()),
            );
            return hasActiveTask ? 3000 : false;
        },
    });
}

export function useRequirementTaskManagementQuery(
    reqId: string | undefined,
    enabled = true,
) {
    return useQuery({
        queryKey: ['requirement', reqId, 'task-management'],
        queryFn: async () => {
            const { data } = await request.get<RequirementTaskManagementResponse>(
                `/api/requirements/${reqId}/task-management`,
            );
            return data;
        },
        enabled: Boolean(reqId) && enabled,
        refetchInterval: (query) => {
            const data = query.state.data as RequirementTaskManagementResponse | undefined;
            return data?.hasRunningTask ? 3000 : false;
        },
    });
}

export function useCardMemberProgressQuery(
    reqId: string | undefined,
    cardId: string | undefined,
    enabled = true,
) {
    return useQuery({
        queryKey: ['requirement', reqId, 'card', cardId, 'member-progress'],
        queryFn: async () => {
            const { data } = await request.get<CardMemberProgress>(
                `/api/requirements/${reqId}/cards/${cardId}/member-progress`,
            );
            return data;
        },
        enabled: Boolean(reqId) && Boolean(cardId) && enabled,
    });
}

export function usePatchCardMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ cardId, patch }: { cardId: string; patch: Partial<Requirement['cards'][string]> }) => {
            const { data } = await request.patch<Requirement>(
                `/api/requirements/${reqId}/cards/${cardId}`,
                patch,
                { skipErrorToast: true },
            );
            return data;
        },
        onMutate: async ({ cardId, patch }) => {
            // 1. 取消任何正在进行的获取，以免覆盖我们的乐观更新
            await qc.cancelQueries({ queryKey: ['requirement', reqId] });

            // 2. 保存之前的状态（快照）
            const previousRequirement = qc.getQueryData<Requirement>(['requirement', reqId]);

            // 3. 乐观地更新缓存（静默修改前端数据）
            if (previousRequirement && previousRequirement.cards) {
                qc.setQueryData<Requirement>(['requirement', reqId], {
                    ...previousRequirement,
                    cards: {
                        ...previousRequirement.cards,
                        [cardId]: {
                            ...previousRequirement.cards[cardId],
                            ...patch,
                        },
                    },
                });
            }

            // 4. 返回包含快照的上下文对象，用于在发生错误时回滚
            return { previousRequirement };
        },
        onError: (_err, _variables, context) => {
            // 如果发生错误，使用之前保存的快照回滚
            if (context?.previousRequirement) {
                qc.setQueryData(['requirement', reqId], context.previousRequirement);
            }
        },
        onSettled: (_data, _err, { cardId, patch }) => {
            // 无论成功还是失败，最终都重新拉取一次真实数据，确保状态一致
            void qc.invalidateQueries({ queryKey: ['requirement', reqId] });
            invalidateRequirementCollectionQueries(qc);
            if (!_err && 'status' in patch) {
                scheduleActivityTimelineRefresh(qc, 'task', cardId);
                scheduleActivityTimelineRefresh(qc, 'requirement', reqId);
            }
        },
    });
}

type PatchCardScheduleBody =
    | { schedules: CardScheduleItemInput[] }
    | { status: CardLifecycleStatus };

export function usePatchCardScheduleMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ cardId, patch }: { cardId: string; patch: PatchCardScheduleBody }) => {
            const { data } = await request.patch<CardDetail>(
                `/api/requirements/${reqId}/cards/${cardId}`,
                patch,
                { skipErrorToast: true },
            );
            return data;
        },
        onSettled: (_data, _err, { cardId, patch }) => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', cardId] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', cardId, 'member-progress'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId] });
            invalidateRequirementCollectionQueries(qc);
            if (!_err && 'status' in patch) {
                scheduleActivityTimelineRefresh(qc, 'task', cardId);
                scheduleActivityTimelineRefresh(qc, 'requirement', reqId);
            }
        },
    });
}

export interface RunSkillMutationResult {
    id: string;
    name?: string;
    taskNo: string;
    status: string;
    assigneeUserId?: string;
    memberProgress?: CardMemberProgress;
}

export interface ArtifactDocument {
    id?: string;
    documentId?: string;
    artifactId?: string;
    taskId?: string;
    name: string;
    fileName?: string;
    body: string;
    format?: string;
    mimeType?: string;
    mime_type?: string;
    sizeBytes?: number;
    previewSource?: 'task-result' | 'document';
    update_at?: string | number | null;
    updated_at?: string | number | null;
    updatedAt?: string | number | null;
    producer?: CardDetailAssignee | null;
    /** LINK 产物的跳转地址 */
    source_url?: string;
}

export interface ArtifactCard {
    cardId: string;
    title: string;
    series: string;
    status: string;
    statusText?: string;
    files: ArtifactDocument[];
}

export interface ArtifactPhase {
    phaseName: string;
    phaseOrder: number;
    cards: ArtifactCard[];
}

export type ArtifactsResponse = ArtifactPhase[];

export function useArtifactsQuery(id: string | undefined) {
    return useQuery({
        queryKey: ['requirement', id, 'artifacts'],
        queryFn: async () => {
            const { data } = await request.get<ArtifactsResponse>(`/api/requirements/${id}/documents`);
            return data;
        },
        enabled: Boolean(id),
        // C-1（REQ-3774）：协作型数据逐个打开聚焦刷新。
        // 全局默认仍是 refetchOnWindowFocus:false，不在这里翻全局开关——
        // 那会让每一个 query 都在切回标签页时重打一遍，代价远大于收益。
        // 这一条是止血：真正的外部变更感知走 SSE（C-3），探针（C-2）兜底；
        // 三档都在，用户切走再切回来这个最常见的场景不必等 30 秒。
        refetchOnWindowFocus: true,
    });
}

export function useUpdateTaskStatusMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ taskId, status }: { taskId: string; status: string }) => {
            const { data } = await request.put(
                `/api/tasks/${taskId}/status`,
                { status },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: () => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement'] });
        },
    });
}

export function useRunSkillMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({
            cardId,
            nodeId,
            skillId,
            skillIds,
            agentId,
            documentIds,
            prompt,
            launchPlatform,
            workItemId,
        }: {
            cardId: string;
            nodeId: string;
            skillId?: string | null;
            /** 多选 Skill（V2 执行面板使用）；可与 Agent 同时传递 */
            skillIds?: string[];
            agentId?: string | null;
            documentIds?: string[];
            prompt?: string;
            /** 启动该任务使用的本地编码工具，跟随任务持久化以便跨会话/刷新显示 */
            launchPlatform?: string;
            /** 当前用户负责的 work-item id；不传时后端按 nodeId + assigneeUserId 兜底 */
            workItemId?: string;
        }) => {
            const payload: {
                nodeId: string;
                skillIds?: string[];
                agentIds?: string[];
                documentIds?: string[];
                prompt: string;
                triggerSource: 'USER';
                launchPlatform?: string;
                workItemId?: string;
            } = {
                nodeId,
                prompt: prompt ?? '',
                triggerSource: 'USER',
            };
            if (launchPlatform && launchPlatform.trim()) {
                payload.launchPlatform = launchPlatform.trim();
            }
            if (workItemId && workItemId.trim()) {
                payload.workItemId = workItemId.trim();
            }
            if (documentIds && documentIds.length > 0) {
                payload.documentIds = documentIds;
            }
            // Agent 与 Skill 可以同时选择，分别传递两侧的选择结果。
            const skillIdList = (skillIds && skillIds.length > 0)
                ? skillIds
                : (skillId ? [skillId] : []);
            if (skillIdList.length > 0) {
                payload.skillIds = skillIdList;
            }
            if (agentId) {
                payload.agentIds = [agentId];
            }
            const { data } = await request.post<RunSkillMutationResult>(
                `/api/requirements/${reqId}/cards/${cardId}/tasks`,
                payload,
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (_data, variables) => {
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', reqId] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId, 'member-progress'] });
        },
    });
}

export interface CompleteMyPartResponse {
    requirementId: string;
    cardId: string;
    cardStatus: CardLifecycleStatus;
    member: CardMemberProgress['members'][number];
    memberProgress: CardMemberProgress;
}

export function useCompleteMyPartMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ cardId, remark }: { cardId: string; remark?: string }) => {
            const { data } = await request.post<CompleteMyPartResponse>(
                `/api/requirements/${reqId}/cards/${cardId}/my-part/complete`,
                { remark: remark ?? '' },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (data, variables) => {
            if (data.memberProgress) {
                qc.setQueryData<CardMemberProgress>(
                    ['requirement', reqId, 'card', variables.cardId, 'member-progress'],
                    data.memberProgress,
                );
                qc.setQueryData<CardDetail>(
                    ['requirement', reqId, 'card', variables.cardId],
                    (current) => current ? { ...current, memberProgress: data.memberProgress } : current,
                );
            }
            void qc.invalidateQueries({ queryKey: ['requirement', reqId] });
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId, 'member-progress'] });
            scheduleActivityTimelineRefresh(qc, 'task', variables.cardId);
            scheduleActivityTimelineRefresh(qc, 'requirement', reqId);
        },
    });
}

export interface CompleteCardResponse {
    requirementId: string;
    cardId: string;
    status: CardLifecycleStatus;
    statusText: string;
    closedBy?: CardMemberProgress['closedBy'];
    closedAt?: number | null;
    memberProgress: CardMemberProgress;
}

export function useCompleteCardMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ cardId, remark }: { cardId: string; remark?: string }) => {
            const { data } = await request.post<CompleteCardResponse>(
                `/api/requirements/${reqId}/cards/${cardId}/complete`,
                { remark: remark ?? '' },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: async (_data, variables) => {
            await qc.invalidateQueries({ queryKey: ['work-items'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId] });
            invalidateRequirementCollectionQueries(qc);
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId, 'member-progress'] });
            scheduleActivityTimelineRefresh(qc, 'task', variables.cardId);
            scheduleActivityTimelineRefresh(qc, 'requirement', reqId);
        },
    });
}

export interface PatchCardDocumentTitleResponse extends CardDetailDocument {
    updatedBy?: string;
    updatedAt: number;
}

export interface PatchCardDocumentInput {
    cardId: string;
    documentId: string;
    name?: string;
    title?: string;
    body?: string;
}

export function usePatchCardDocumentTitleMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({
            cardId,
            documentId,
            name,
            title,
            body,
        }: PatchCardDocumentInput) => {
            const { data } = await request.patch<PatchCardDocumentTitleResponse>(
                `/api/requirements/${reqId}/cards/${cardId}/documents/${documentId}`,
                {
                    ...(name !== undefined ? { name } : {}),
                    ...(title !== undefined ? { title } : {}),
                    ...(body !== undefined ? { body } : {}),
                },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (_data, variables) => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'documents'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'artifacts'] });
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'card', variables.cardId] });
        },
    });
}

// ─── Rollback system ──────────────────────────────────────────────────────────

export type RollbackReason = 'REQUIREMENT_CHANGE' | 'MISTAKE' | 'OTHER';

export interface AuditDisplayField {
    key: string;
    label: string;
    value: unknown;
    type: string;
    isRichText?: boolean;
}

export interface AuditLogItem {
    id: string;
    resourceType: string;
    resourceId: string | null;
    actionType: string;
    actorId: string;
    actorName: string;
    actorAvatarUrl?: string;
    createdAt: number;
    prevState?: Record<string, unknown>;
    context?: Record<string, unknown>;
    displayFields: AuditDisplayField[];
}

export interface AuditLogListData {
    total: number;
    page: number;
    pageSize: number;
    list: AuditLogItem[];
}

export interface RollbackPreviewCard {
    cardId: string;
    title: string;
    status: string;
    statusText: string;
    phaseCode: string;
    phaseName: string;
    isSamePhase: boolean;
}

export interface RollbackPreviewResponse {
    hasDownstreamDone: boolean;
    affectedCards: RollbackPreviewCard[];
}

export function useRollbackCardMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({
            cardId,
            reason,
            reasonDetail,
        }: {
            cardId: string;
            reason: RollbackReason;
            reasonDetail: string;
        }) => {
            const { data } = await request.post<{ ok: boolean; requirement: Requirement; affectedCardIds: string[] }>(
                `/api/requirements/${reqId}/cards/${cardId}/rollback`,
                { rollbackReason: reason, reasonDetail },
                { skipErrorToast: true },
            );
            return { cardId, ...data };
        },
        onSuccess: async ({ cardId, requirement }) => {
            // Replace requirement cache with authoritative server data
            qc.setQueryData<Requirement>(['requirement', reqId], requirement);
            await qc.invalidateQueries({ queryKey: ['work-items'] });
            void qc.invalidateQueries({
                queryKey: ['requirement', reqId, 'card', cardId],
            });
            void qc.invalidateQueries({
                queryKey: ['requirement', reqId, 'card', cardId, 'auditLogs'],
            });
            void qc.invalidateQueries({
                queryKey: ['requirement', reqId, 'card', cardId, 'member-progress'],
            });
            invalidateRequirementCollectionQueries(qc);
            scheduleActivityTimelineRefresh(qc, 'task', cardId);
            scheduleActivityTimelineRefresh(qc, 'requirement', reqId);
        },
    });
}

export function useRollbackPreviewQuery(
    reqId: string,
    cardId: string,
    options?: Partial<UseQueryOptions<RollbackPreviewResponse>>,
) {
    return useQuery<RollbackPreviewResponse>({
        queryKey: ['requirement', reqId, 'card', cardId, 'rollback-preview'],
        queryFn: async () => {
            const { data } = await request.get<RollbackPreviewResponse>(
                `/api/requirements/${reqId}/cards/${cardId}/rollback-preview`,
            );
            return data;
        },
        enabled: Boolean(reqId) && Boolean(cardId),
        staleTime: 30_000,
        ...options,
    });
}

export function useCardChangelogsQuery(
    reqId: string,
    cardId: string,
    options?: Partial<UseQueryOptions<AuditLogListData>>,
) {
    return useQuery<AuditLogListData>({
        queryKey: ['requirement', reqId, 'card', cardId, 'auditLogs'],
        queryFn: async () => {
            const { data } = await request.get<AuditLogListData>('/api/audit-logs', {
                params: {
                    resourceType: 'requirement_card',
                    resourceId: cardId,
                    actionType: 'card_rollback',
                    page: 1,
                    pageSize: 50,
                },
            });
            return data;
        },
        enabled: Boolean(reqId) && Boolean(cardId),
        staleTime: 30_000,
        ...options,
    });
}

// ─── Comments ─────────────────────────────────────────────────────────────────

export interface CommentAuthor {
    id: string;
    userKey?: string;
    username: string;
    avatarUrl?: string;
}

export interface Comment {
    id: string;
    requirementId?: string;
    entityId?: string;
    entityType: string;
    parentId: string | null;
    content: string;
    author: CommentAuthor | null;
    mentionedUsers?: CommentAuthor[];
    replyCount: number;
    createdAt: number;
    updatedAt: number;
}

export interface CommentsResponse {
    requirementId?: string;
    entityId?: string;
    list: Comment[];
    total: number;
    page: number;
    pageSize: number;
}

export interface CreateCommentInput {
    content: string;
    parentId?: string;
    mentionedUserIds?: string[];
}

export interface PatchCommentInput {
    content?: string;
    mentionedUserIds?: string[];
}

export function useCommentsQuery(
    reqId: string | undefined,
    params?: { page?: number; pageSize?: number; parentId?: string },
    options?: Omit<UseQueryOptions<CommentsResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery<CommentsResponse>({
        queryKey: ['requirement', reqId, 'comments', params?.page, params?.pageSize, params?.parentId],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (params?.page) sp.set('page', String(params.page));
            if (params?.pageSize) sp.set('pageSize', String(params.pageSize));
            if (params?.parentId) sp.set('parentId', params.parentId);
            const qs = sp.toString();
            const { data } = await request.get<CommentsResponse>(
                qs ? `/api/requirements/${reqId}/comments?${qs}` : `/api/requirements/${reqId}/comments`,
            );
            return data;
        },
        enabled: Boolean(reqId),
        ...options,
    });
}

export function useCreateCommentMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (body: CreateCommentInput) => {
            const { data } = await request.post<Comment>(`/api/requirements/${reqId}/comments`, body);
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'comments'] });
        },
    });
}

export function usePatchCommentMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ commentId, patch }: { commentId: string; patch: PatchCommentInput }) => {
            const { data } = await request.patch<Comment>(
                `/api/requirements/${reqId}/comments/${commentId}`,
                patch,
            );
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'comments'] });
        },
    });
}

export function useDeleteCommentMutation(reqId: string) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (commentId: string) => {
            await request.delete(`/api/requirements/${reqId}/comments/${commentId}`);
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['requirement', reqId, 'comments'] });
        },
    });
}

export type GenericCommentEntityType = 'requirement' | 'card' | 'project' | 'issue' | 'bug';

export interface GenericCommentsQuery {
    entityId?: string;
    entityType?: GenericCommentEntityType;
    page?: number;
    pageSize?: number;
    parentId?: string | null;
}

export interface CreateGenericCommentInput {
    content: string;
    entityType: GenericCommentEntityType;
    entityId: string;
    parentId?: string | null;
    mentionedUserIds?: string[] | null;
}

export interface PatchGenericCommentInput {
    content?: string;
    mentionedUserIds?: string[] | null;
}

export function useGenericCommentsQuery(
    query: GenericCommentsQuery,
    options?: Omit<UseQueryOptions<CommentsResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery<CommentsResponse>({
        queryKey: ['comments', query.entityType, query.entityId, query.page, query.pageSize, query.parentId ?? null],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (query.entityId) sp.set('entityId', query.entityId);
            if (query.entityType) sp.set('entityType', query.entityType);
            if (query.page) sp.set('page', String(query.page));
            if (query.pageSize) sp.set('pageSize', String(query.pageSize));
            if (query.parentId) sp.set('parentId', query.parentId);
            const { data } = await request.get<CommentsResponse>(`/api/comments?${sp.toString()}`);
            return data;
        },
        enabled: Boolean(query.entityId) && (options?.enabled ?? true),
        ...options,
    });
}

export function useCreateGenericCommentMutation(entityId: string, entityType: GenericCommentEntityType) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (body: Omit<CreateGenericCommentInput, 'entityId' | 'entityType'>) => {
            const { data } = await request.post<Comment>('/api/comments', {
                ...body,
                entityId,
                entityType,
            });
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['comments', entityType, entityId] });
        },
    });
}

export function usePatchGenericCommentMutation(entityId: string, entityType: GenericCommentEntityType) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ commentId, patch }: { commentId: string; patch: PatchGenericCommentInput }) => {
            const { data } = await request.patch<Comment>(`/api/comments/${commentId}`, patch);
            return data;
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['comments', entityType, entityId] });
        },
    });
}

export function useDeleteGenericCommentMutation(entityId: string, entityType: GenericCommentEntityType) {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (commentId: string) => {
            await request.delete(`/api/comments/${commentId}`);
        },
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['comments', entityType, entityId] });
        },
    });
}

export interface CreateTaskResult {
    id: string;
    taskNo: string;
    status: string;
}

export function useCreateTaskMutation() {
    return useMutation({
        mutationFn: async (payload: {
            workItemId: string;
            skillIds?: string[];
            agentIds?: string[];
            prompt?: string;
            triggerSource?: string;
            launchPlatform?: string;
        }) => {
            const { data } = await request.post<CreateTaskResult>(
                '/api/tasks',
                {
                    workItemId: payload.workItemId,
                    skillIds: payload.skillIds,
                    agentIds: payload.agentIds,
                    prompt: payload.prompt ?? '',
                    triggerSource: payload.triggerSource ?? 'USER',
                    launchPlatform: payload.launchPlatform,
                },
                { skipErrorToast: true },
            );
            return data;
        },
    });
}

export interface TaskDetail {
    id: string;
    taskNo: string;
    requirement_id?: string;
    requirement_node_id?: string;
    work_item_id?: string;
    card_id?: string;
    task_type?: string;
    prompt?: string;
    status: string;
    status_note?: string;
    result_text?: string;
    summary?: string;
    rendered_prompt?: string;
    created_at?: number;
    updated_at?: number;
}

export interface TaskSummary {
    id: string;
    task_no?: string;
    work_item_id?: string;
    status: string;
    result_summary?: string;
    external_run_id?: string;
    started_at?: number;
    finished_at?: number;
    error_message?: string;
    created_at?: number;
    updated_at?: number;
}

export async function fetchTasksByWorkItem(workItemId: string | undefined | null): Promise<TaskSummary[]> {
    if (!workItemId) return [];
    const { data } = await request.get<{ tasks?: TaskSummary[] }>('/api/tasks', {
        params: { work_item_id: workItemId },
    });
    return data.tasks ?? [];
}

export function useTasksByWorkItemQuery(
    workItemId: string | undefined | null,
    enabled = true,
    polling = false,
) {
    return useQuery({
        queryKey: ['tasks', 'work-item', workItemId],
        queryFn: () => fetchTasksByWorkItem(workItemId),
        enabled: Boolean(workItemId) && enabled,
        refetchInterval: (query) => {
            if (!polling) return false;
            const data = query.state.data as TaskSummary[] | undefined;
            if (!data) return 3000;
            const hasActiveTask = data.some(
                (task) => !TASK_TERMINAL_STATUSES.has(String(task.status ?? '').trim().toLowerCase()),
            );
            return hasActiveTask ? 3000 : false;
        },
    });
}

export function useTaskDetailQuery(taskId: string | undefined | null, polling = false) {
    return useQuery({
        queryKey: ['task', taskId],
        queryFn: async () => {
            const { data } = await request.get<TaskDetail>(`/api/tasks/${taskId}`);
            return data;
        },
        enabled: Boolean(taskId),
        refetchInterval: (query) => {
            if (!polling) return false;
            const data = query.state.data as TaskDetail | undefined;
            if (!data) return 3000;
            const status = String(data.status ?? '').trim().toLowerCase();
            return TASK_TERMINAL_STATUSES.has(status) ? false : 3000;
        },
    });
}

export async function fetchTaskRenderedPrompt(
    taskId: string,
    options?: { platform?: string; gatewayVersion?: string },
): Promise<string> {
    const { data } = await request.get<TaskDetail>(`/api/tasks/${taskId}`, {
        params: {
            render_prompt: 1,
            prompt_platform: options?.platform,
            prompt_version: options?.gatewayVersion,
        },
        skipErrorToast: true,
    });
    return String(data.rendered_prompt ?? '').trim();
}
