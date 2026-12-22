import { analytics, TASK_EVENTS, analyticsErrorCode } from '@/lib/analytics';
import type { UserSkillsResponse } from './globalSkillApi';
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { useBlockRequirementRead } from './requirementDeletion';
import { invalidateRequirementCollectionQueries } from './requirementApi';
import { scheduleActivityTimelineRefresh } from '@/api/activityApi';
import { getWorkItemsRefetchInterval } from './workItemsQueryPolicy';
import { workItemPatchAffectsWorkbenchProjection } from './workItemProjectionModel';
import { collectLoadedRecommendationSkillIDs } from '@/views/requirement-lifecycle/execution-panel/skillRecommendationModel';
import type {
    CreateWorkItemPayload,
    PatchWorkItemPayload,
    WorkItem,
    WorkItemsListResponse,
} from '@/types/requirementWorkflow';

export interface WorkItemsQuery {
    requirementId?: string;
    requirementNodeId?: string;
    bugId?: string;
    workItemType?: string;
    assigneeUserId?: string;
    mine?: boolean;
    status?: string;
    q?: string;
    sortBy?: 'created_at' | 'planned_start_at' | 'planned_end_at' | string;
    sortOrder?: 'asc' | 'desc' | string;
    offset?: number;
    limit?: number;
}

function buildWorkItemsSearchParams(query: WorkItemsQuery): string {
    const sp = new URLSearchParams();
    if (query.requirementId) sp.set('requirement_id', query.requirementId);
    if (query.requirementNodeId) sp.set('requirement_node_id', query.requirementNodeId);
    if (query.bugId) sp.set('bug_id', query.bugId);
    if (query.workItemType) sp.set('work_item_type', query.workItemType);
    if (query.assigneeUserId) sp.set('assignee_user_id', query.assigneeUserId);
    if (query.mine) sp.set('mine', 'true');
    if (query.status) sp.set('status', query.status);
    if (query.q) sp.set('q', query.q);
    if (query.sortBy) sp.set('sort_by', query.sortBy);
    if (query.sortOrder) sp.set('sort_order', query.sortOrder);
    if (query.offset != null) sp.set('offset', String(query.offset));
    if (query.limit != null) sp.set('limit', String(query.limit));
    const text = sp.toString();
    return text ? `?${text}` : '';
}

export async function fetchWorkItem(id: string): Promise<WorkItem> {
    const { data } = await request.get<WorkItem>(`/api/work-items/${encodeURIComponent(id)}`);
    return data;
}

export interface UseWorkItemsQueryOptions {
    pollWhileInProgress?: boolean;
    skipErrorToast?: boolean;
}

/**
 * `pollWhileInProgress`：仅当调用方明确需要"后台自动 3s 刷新"时才开。
 *
 * 默认关掉的原因：work-item 的状态变化都源于用户主动的 PATCH/create mutation，
 * 而这些 mutation 的 onSuccess 已经 invalidate `['work-items']` 触发刷新；
 * task 维度的实时状态另有 `useCardDetailQuery` 在轮询。
 * 同节点下三处面板各自挂这个 hook 全部默认 3s 轮询会重复发请求且没有收益。
 */
export function useWorkItemsQuery(
    query: WorkItemsQuery,
    enabled = true,
    options: UseWorkItemsQueryOptions = {},
) {
    const blocked = useBlockRequirementRead(query.requirementId);
    return useQuery({
        queryKey: ['work-items', query],
        queryFn: async ({ signal }) => {
            const { data } = await request.get<WorkItemsListResponse>(
                `/api/work-items${buildWorkItemsSearchParams(query)}`,
                { signal, skipErrorToast: options.skipErrorToast },
            );
            return data;
        },
        enabled: enabled && !blocked,
        refetchInterval: options.pollWhileInProgress
            ? (result) => {
                const data = result.state.data as WorkItemsListResponse | undefined;
                const hasRunning = data?.items?.some((item) => item.status === 'in_progress');
                return hasRunning ? 3000 : false;
            }
            : (result) => getWorkItemsRefetchInterval(result.state.data),
        // C-1（REQ-3774）：需求抽屉的任务列表是协作型数据，切回标签页要重拉。
        // 2026-09-10 test 实测：不开这条，外部建的工作项切回来也不出现。
        refetchOnWindowFocus: true,
    });
}

/** Requirement detail documents need every work item, not only the first API page. */
export function useRequirementDocumentWorkItemsQuery(requirementId: string, enabled = true) {
    const blocked = useBlockRequirementRead(requirementId);
    return useInfiniteQuery({
        queryKey: ['work-items', 'requirement-documents', requirementId],
        queryFn: async ({ pageParam }) => {
            const { data } = await request.get<WorkItemsListResponse>(
                `/api/work-items${buildWorkItemsSearchParams({
                    requirementId,
                    workItemType: 'requirement',
                    sortBy: 'planned_start_at',
                    sortOrder: 'asc',
                    offset: pageParam,
                    limit: 100,
                })}`,
            );
            return data;
        },
        initialPageParam: 0,
        getNextPageParam: (lastPage) => {
            const nextOffset = lastPage.offset + lastPage.items.length;
            return lastPage.items.length > 0 && nextOffset < lastPage.total ? nextOffset : undefined;
        },
        enabled: Boolean(requirementId) && enabled && !blocked,
        refetchOnWindowFocus: true,
    });
}

export function useCreateWorkItemMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async (payload: CreateWorkItemPayload) => {
            const { data } = await request.post<WorkItem>('/api/work-items', payload, {
                skipErrorToast: true,
            });
            return data;
        },
        onSuccess: (item) => {
            void qc.invalidateQueries({ queryKey: ['work-items'] });
            void qc.invalidateQueries({ queryKey: ['workbench', 'board'] });
            void qc.invalidateQueries({ queryKey: ['workbench', 'work-items'] });
            if (item?.requirementId) {
                void qc.invalidateQueries({ queryKey: ['requirement', item.requirementId] });
                if ('plannedStartAt' in item || 'plannedEndAt' in item) {
                    scheduleActivityTimelineRefresh(qc, 'task', item.id);
                    scheduleActivityTimelineRefresh(qc, 'requirement', item.requirementId);
                }
            }
        },
    });
}

export interface WorkItemSkillSummary {
    id: string;
    skillKey?: string;
    name: string;
    displayName?: string;
    description?: string;
    category?: string;
    visibility: 'PRIVATE' | 'USERS_GRANTS' | 'PUBLIC';
    favoriteCount: number;
    isFavorited: boolean;
    callCount: number;
    nodeUseCount: number;
    recommendReason: 'NODE_USAGE' | 'CATEGORY_MATCH' | 'FAVORITED' | 'POPULAR' | 'GENERAL' | 'MATURITY';
}

export interface WorkItemSkillsResponse {
    skills: WorkItemSkillSummary[];
    total: number;
    offset: number;
    limit: number;
    hasMore: boolean;
}

/** GET /api/work-items/:id/skills —— 当前用户可见 Skill 的推荐、搜索与 5 条分页。 */
export function useWorkItemSkillsInfiniteQuery(
    workItemId: string | undefined,
    keyword: string,
    enabled = true,
    useUserLibrary = false,
) {
    const id = workItemId?.trim() ?? '';
    const q = keyword.trim();
    return useInfiniteQuery({
        queryKey: [useUserLibrary ? 'local-tool-user-skills' : 'work-items', id, 'skills', q],
        queryFn: async ({ pageParam }) => {
            if (useUserLibrary) {
                const { data } = await request.get<UserSkillsResponse>('/api/user/skills');
                const skills: WorkItemSkillSummary[] = (data.list ?? [])
                    .filter(skill => skill.status === 'ACTIVE' && `${skill.displayName ?? ''} ${skill.name} ${skill.description ?? ''} ${skill.skillKey}`.toLocaleLowerCase().includes(q.toLocaleLowerCase()))
                    .map(skill => ({ ...skill, favoriteCount: 0, isFavorited: false, callCount: 0, nodeUseCount: 0, recommendReason: 'GENERAL' }));
                return { skills, total: skills.length, offset: 0, limit: skills.length, hasMore: false };
            }
            const params = new URLSearchParams({ offset: String(pageParam.offset), limit: '5' });
            for (const excludeId of pageParam.excludeIds) {
                params.append('exclude_id', excludeId);
            }
            if (q) params.set('q', q);
            const { data } = await request.get<WorkItemSkillsResponse>(
                `/api/work-items/${encodeURIComponent(id)}/skills?${params.toString()}`,
            );
            return data;
        },
        initialPageParam: { offset: 0, excludeIds: [] as string[] },
        getNextPageParam: (lastPage, allPages) => (
            lastPage.hasMore ? {
                offset: allPages.reduce((sum, page) => sum + page.skills.length, 0),
                excludeIds: collectLoadedRecommendationSkillIDs(allPages),
            } : undefined
        ),
        enabled: (useUserLibrary || Boolean(id)) && enabled,
        staleTime: 30_000,
    });
}

export function usePatchWorkItemMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, patch }: { id: string; patch: PatchWorkItemPayload }) => {
            const dimensions = { work_item_id: id, status: patch.status };
            try {
                const { data } = await request.patch<WorkItem>(`/api/work-items/${id}`, patch, {
                    skipErrorToast: true,
                });
                if (patch.status) analytics.track(TASK_EVENTS.STATUS_RESULT, { result: 'success', ...dimensions, requirement_id: data.requirementId });
                return data;
            } catch (error) {
                if (patch.status) analytics.track(TASK_EVENTS.STATUS_RESULT, { result: 'fail', ...dimensions, error_code: analyticsErrorCode(error) });
                throw error;
            }
        },
        onSuccess: (item, variables) => {
            void qc.invalidateQueries({ queryKey: ['work-items'] });
            void qc.invalidateQueries({ queryKey: ['work-item', variables.id] });
            if (item?.requirementId) {
                void qc.invalidateQueries({ queryKey: ['requirement', item.requirementId] });
                if ('status' in variables.patch) {
                    invalidateRequirementCollectionQueries(qc);
                }
            }
            if (workItemPatchAffectsWorkbenchProjection(variables.patch)) {
                void qc.invalidateQueries({ queryKey: ['workbench', 'board'] });
                void qc.invalidateQueries({ queryKey: ['workbench', 'work-items'] });
            }
            const activityFields = ['planned_start_at', 'planned_end_at', 'status', 'assignee_user_id', 'assigneeUserId', 'title'];
            if (activityFields.some((field) => field in variables.patch)) {
                scheduleActivityTimelineRefresh(qc, 'task', variables.id);
                scheduleActivityTimelineRefresh(qc, 'requirement', item?.requirementId);
            }
        },
    });
}

export function useDeleteWorkItemMutation() {
    const qc = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, requirementId }: { id: string; requirementId?: string }) => {
            await request.delete(`/api/work-items/${id}`, {
                skipErrorToast: true,
            });
            return { id, requirementId };
        },
        onSuccess: ({ id, requirementId }) => {
            void qc.invalidateQueries({ queryKey: ['work-items'] });
            void qc.invalidateQueries({ queryKey: ['workbench', 'board'] });
            void qc.invalidateQueries({ queryKey: ['workbench', 'work-items'] });
            scheduleActivityTimelineRefresh(qc, 'task', id);
            if (requirementId) {
                void qc.invalidateQueries({ queryKey: ['requirement', requirementId] });
                scheduleActivityTimelineRefresh(qc, 'requirement', requirementId);
            }
        },
    });
}
