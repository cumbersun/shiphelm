import type { WorkbenchBoardGroupKind } from '@/views/workbench/board/workbenchBugContracts';
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';
import type { ActivityTimelineItem } from './activityApi';
import type { BoardBugProgress } from './bugProgressTypes';
import { WORKBENCH_DEFAULT_MESSAGE_FILTER, WORKBENCH_DEFAULT_QUICK_FILTER, type WorkbenchMessageFilter, type WorkbenchQuickFilter } from '@/views/workbench/board/workbenchFilterContracts';

/** 工作项状态（已跳过不在工作台展示）。 */
export type WorkItemStatus = 'pending' | 'in_progress' | 'completed' | string;

export interface WorkItemAssignee {
    id: string;
    name: string;
}

export interface WorkItemRequirement {
    id: string;
    title: string;
    priority: string;
    businessId?: string;
    spaceId?: string;
    spaceName?: string;
}

export interface WorkItemNode {
    id: string;
    cardId?: string;
    title: string;
}

export interface WorkItemDoc {
    id?: string;
    documentId?: string;
    artifactId?: string;
    taskId?: string;
    name: string;
    fileName?: string;
    format?: string;
    mimeType?: string;
    previewSource?: string;
    updatedBy?: string;
    updatedByName?: string;
    createdAt?: number;
    updatedAt?: number;
}

export interface WorkItemBug {
    id: string;
    bugNo?: string;
    title: string;
    status: string;
    severity?: string;
    bugType?: string;
    clientType?: string;
    primaryBusinessId?: string;
    discoveryMethod?: string;
    discoveryPhase?: string;
    updatedAt?: string;
}

export interface WorkItem {
    id: string;
    /** 任务名（work_items.title）。显示标题 = requirement.title · taskTitle */
    taskTitle: string;
    workItemType: string;
    status: WorkItemStatus;
    assignee: WorkItemAssignee | null;
    plannedStartAt?: string;
    plannedEndAt?: string;
    estimateDays?: string;
    completedAt?: string;
    requirement: WorkItemRequirement;
    node: WorkItemNode;
    bug?: WorkItemBug | null;
    docs: WorkItemDoc[];
}

// ---- 筛选条件（与后端 FilterCondition 同构）----
export type ConditionField = 'priority' | 'status' | 'workbenchGroupStatus' | 'assignee' | 'discoverer' | 'taskName' | 'dueDate' | 'bugTitle' | 'bugStatus' | 'severity' | 'bugType' | 'clientType' | 'primaryBusiness' | 'discoveryMethod' | 'discoveryPhase' | 'relatedRequirement';
export type ConditionOp = 'in' | 'nin' | 'eq' | 'neq' | 'gte' | 'lte';
export type ConditionLogic = 'and' | 'or';

export interface WorkItemFilterCondition {
    spaceId: string;
    workItemType: string;
    field: ConditionField;
    op: ConditionOp;
    values: string[];
}

export type DueOp = 'before' | 'after' | 'eq';
export interface WorkItemDueFilter {
    op: DueOp;
    date: string; // YYYY-MM-DD
}

export type SortField = 'dueDate' | 'taskTitle' | 'assignee' | 'status';
export type SortOrder = 'asc' | 'desc';
export interface WorkItemSort {
    field: SortField;
    order: SortOrder;
}

export interface WorkItemsQuery {
    conditions: WorkItemFilterCondition[];
    conditionLogic?: ConditionLogic;
    filterConditions?: WorkItemFilterCondition[];
    filterConditionLogic?: ConditionLogic;
    taskName?: string;
    due?: WorkItemDueFilter | null;
    showTerminated?: boolean;
    sort?: WorkItemSort;
    page: number;
    pageSize: number;
}

export interface WorkItemsQueryResponse {
    list: WorkItem[];
    total: number;
    page: number;
    pageSize: number;
}

export async function fetchWorkItems(query: WorkItemsQuery): Promise<WorkItemsQueryResponse> {
    const { data } = await request.post<WorkItemsQueryResponse>('/api/workbench/work-items/query', query);
    return {
        list: data.list ?? [],
        total: data.total ?? 0,
        page: data.page ?? query.page,
        pageSize: data.pageSize ?? query.pageSize,
    };
}

export async function fetchAllWorkItems(query: WorkItemsQuery): Promise<WorkItemsQueryResponse> {
    const list: WorkItem[] = [];
    let nextQuery = { ...query, page: 1 };
    while (true) {
        const result = await fetchWorkItems(nextQuery);
        list.push(...result.list);
        if (result.page * result.pageSize >= result.total) {
            return { ...result, list, page: 1 };
        }
        if (result.list.length === 0 || result.pageSize <= 0) {
            throw new Error('任务列表未完整加载，请重试');
        }
        nextQuery = { ...query, page: result.page + 1, pageSize: result.pageSize };
    }
}

export function useWorkItemsQuery(query: WorkItemsQuery, enabled = true, allPages = false) {
    return useQuery({
        queryKey: allPages ? ['workbench', 'work-items', query, 'all-pages'] as const : ['workbench', 'work-items', query] as const,
        queryFn: () => allPages ? fetchAllWorkItems(query) : fetchWorkItems(query),
        staleTime: allPages ? 0 : undefined,
        placeholderData: keepPreviousData,
        enabled,
        // C-1（REQ-3774）：协作型数据逐个打开聚焦刷新。
        // 全局默认仍是 refetchOnWindowFocus:false，不在这里翻全局开关——
        // 那会让每一个 query 都在切回标签页时重打一遍，代价远大于收益。
        // 这一条是止血：真正的外部变更感知走 SSE（C-3），探针（C-2）兜底；
        // 用户切回标签页时立即刷新，不依赖定时轮询。
        refetchOnWindowFocus: true,
    });
}

// ---- 分组计数 ----
export interface WorkItemCountGroup {
    key: string;
    conditions: WorkItemFilterCondition[];
    conditionLogic?: ConditionLogic;
    taskName?: string;
    due?: WorkItemDueFilter | null;
}

export interface WorkItemCountsResponse {
    counts: Record<string, number>;
}

export async function fetchWorkItemCounts(groups: WorkItemCountGroup[]): Promise<Record<string, number>> {
    const { data } = await request.post<WorkItemCountsResponse>('/api/workbench/work-items/counts', { groups });
    return data.counts ?? {};
}

export function useWorkItemCountsQuery(groups: WorkItemCountGroup[]) {
    return useQuery({
        queryKey: ['workbench', 'work-items', 'counts', groups] as const,
        queryFn: () => fetchWorkItemCounts(groups),
    });
}

export interface PatchWorkbenchWorkItemInput {
    title?: string;
    assignee_user_id?: string;
    status?: string;
    planned_start_at?: string | null;
    planned_end_at?: string | null;
    estimate_days?: number;
    expected_updated_at?: string;
}

export interface PatchWorkbenchWorkItemResponse {
    id: string;
    title: string;
    updatedAt: string;
}

// ---- 个人工作看板（Figma 2637:285153 / PRD v0.2）----
export type BoardStatus = 'pending' | 'in_progress' | 'pending_review' | 'completed';

export interface BoardAssignee {
    id: string;
    name: string;
    avatarUrl?: string;
}

export interface BoardBug {
    id: string;
    bugNo?: string;
    status?: string;
    severity?: string;
    bugType?: string;
    clientType?: string;
    discoveryMethod?: string;
    discoveryPhase?: string;
    primaryBusinessId?: string;
}

export interface BoardTaskProgress {
    resultId: string;
    resultType: string;
    urgency: 'RED' | 'YELLOW' | 'GREEN' | 'NONE' | string;
    actionRequired: boolean;
    actionCode: string;
    actionText: string;
    reasonText: string;
    calculationState: 'VALID' | 'WAITING_AI_RESULT' | string;
    evaluatedAt: string;
    abeeProjectionStatus: string;
    abeeCommentId?: string;
    abeeLocatable: boolean;
}

export interface BoardCard {
    workItemNo?: string;
    missionNo?: string;
    workItemType?: string;
    taskType?: 'normal' | 'acceptance';
    id: string;
    kind: 'task' | 'bug';
    taskKind?: string;
    taskSubType?: string;
    source?: 'independent';
    canEdit?: boolean;
    title: string;
    priority: 'P0' | 'P1' | 'P2' | 'P3' | string;
    status: BoardStatus;
    hasMaterials: boolean;
    overdueHint?: boolean;
    scheduleStart?: string;
    scheduleEnd?: string;
    completedAt?: string;
    updatedAt: string;
    createdAt?: string;
    assignee: BoardAssignee;
    assigneeUserIds?: string[];
    /** 当前执行人，服务端已去重并将当前用户置前；空数组不得回退到关注人。 */
    assignees?: BoardAssignee[];
    recommendationRank?: number | null;
    displayOrder?: number;
    parentRequirementId?: string;
    parentRequirementTitle?: string;
    parentRequirementNo?: string;
    requirementSummary?: string;
    bug?: BoardBug;
    taskProgress?: BoardTaskProgress;
    bugProgress?: BoardBugProgress;
}

export interface WorkbenchGroupSortKey {
    referenceDay: string;
    actionRank: number;
    urgencyRank: number;
    taskPriorityRank: number;
    targetDate?: string;
    createdAt?: string;
    overdueRank: number;
    unscheduledRank: number;
    distanceDays: number;
    sortDate?: string;
    id: string;
}

export interface BoardGroup {
    displayOrder?: number;
    sortKey?: WorkbenchGroupSortKey;
    kind?: WorkbenchBoardGroupKind;
    source?: 'independent';
    requirementId?: string;
    requirementTitle: string;
    cards: BoardCard[];
}

export interface BoardColumn {
    status: BoardStatus;
    count: number;
    groups: BoardGroup[];
    nextCursor?: string;
    hasMore?: boolean;
}

export interface BoardResponse {
    columns: BoardColumn[];
    generatedAt: string;
    boardVersion?: string;
    recommendationVersion?: string;
}

export interface BoardColumnPageResponse {
    column: BoardColumn;
    generatedAt: string;
    boardVersion?: string;
    recommendationVersion?: string;
}

export const WORKBENCH_BOARD_PAGE_SIZE = 30;

export const workbenchBoardQueryKey = (quickFilter: WorkbenchQuickFilter, currentStageOnly = false) => [
    'workbench', 'board', quickFilter,
    ...(currentStageOnly ? ['current-stage-only'] : []),
] as const;

export async function fetchWorkbenchBoard(quickFilter: WorkbenchQuickFilter = WORKBENCH_DEFAULT_QUICK_FILTER, currentStageOnly = false): Promise<BoardResponse> {
    type Mission = Omit<BoardCard, 'kind' | 'hasMaterials'> & { kind: 'mission'; missionNo?: string };
    type Column = BoardColumn & { missions?: Mission[]; missionCount?: number };
    const { data } = await request.post<Omit<BoardResponse, 'columns'> & { columns: Column[] }>('/api/workbench/board/query', { quickFilter, ...(currentStageOnly ? { currentStageOnly: true } : {}) });
    return {
        generatedAt: data.generatedAt,
        boardVersion: data.boardVersion,
        recommendationVersion: data.recommendationVersion,
        columns: (data.columns ?? []).map(({ missions, missionCount, ...column }) => {
            if (!missions) return column;
            // Keep one normalized cache for existing edits/dragging; missions form a separate tail block.
            const cards: BoardCard[] = missions.map(mission => ({ ...mission, kind: 'task', source: 'independent', hasMaterials: false }));
            return {
                ...column,
                count: column.count + (missionCount ?? cards.length),
                groups: cards.length ? [...column.groups, { source: 'independent' as const, requirementTitle: '临时任务', cards }] : column.groups,
                hasMore: false,
                nextCursor: undefined,
            };
        }),
    };
}

export async function fetchWorkbenchBoardColumnPage(status: BoardStatus, cursor: string, quickFilter: WorkbenchQuickFilter = WORKBENCH_DEFAULT_QUICK_FILTER, currentStageOnly = false): Promise<BoardColumnPageResponse> {
    const { data } = await request.post<BoardColumnPageResponse>('/api/workbench/board/query', {
        status,
        cursor,
        quickFilter,
        pageSize: WORKBENCH_BOARD_PAGE_SIZE,
        ...(currentStageOnly ? { currentStageOnly: true } : {}),
    }, { skipErrorToast: true });
    return data;
}

export function useWorkbenchBoardQuery(quickFilter: WorkbenchQuickFilter = WORKBENCH_DEFAULT_QUICK_FILTER, currentStageOnly = false) {
    return useQuery({
        queryKey: workbenchBoardQueryKey(quickFilter, currentStageOnly),
        queryFn: () => fetchWorkbenchBoard(quickFilter, currentStageOnly),
        // C-1（REQ-3774）：协作型数据逐个打开聚焦刷新。
        // 全局默认仍是 refetchOnWindowFocus:false，不在这里翻全局开关——
        // 那会让每一个 query 都在切回标签页时重打一遍，代价远大于收益。
        // 这一条是止血：真正的外部变更感知走 SSE（C-3），探针（C-2）兜底；
        // 用户切回标签页时立即刷新，不依赖定时轮询。
        refetchOnWindowFocus: true,
        // 全量看板不做定时轮询；保留聚焦、手动刷新及操作后的查询失效。
        refetchInterval: false,
    });
}

export async function transitionWorkbenchCard(id: string, targetStatus: BoardStatus, expectedUpdatedAt: string) {
    const { data } = await request.post<{ id: string; from: BoardStatus; to: BoardStatus; updatedAt: string }>(
        `/api/workbench/work-items/${encodeURIComponent(id)}/transition`,
        { targetStatus, expectedUpdatedAt },
        { skipErrorToast: true },
    );
    return data;
}

export interface WorkbenchMentionAuthor {
    id: string;
    name: string;
    avatarUrl?: string;
}

export interface WorkbenchMention {
    taskSource?: 'independent';
    spaceId?: string;
    id: string;
    parentCommentId?: string;
    objectType: 'requirement' | 'task' | 'project' | 'bug' | 'feedback';
    objectId: string;
    objectTitle: string;
    objectNo?: string;
    requirementId?: string;
    requirementTitle?: string;
    requirementNo?: string;
    author: WorkbenchMentionAuthor;
    type: 'mention' | 'task_urge';
    content: string;
    at: string;
    read: boolean;
    contextLabel?: string;
    origin?: ActivityTimelineItem['origin'];
    taskProgress?: ActivityTimelineItem['taskProgress'];
    bugProgress?: ActivityTimelineItem['bugProgress'];
    bugProgressHandlerName?: string;
    taskProgressHandlerName?: string;
    taskCompleted?: boolean;
    nodeCode?: string;
}

export interface WorkbenchMentionsResponse {
    list: WorkbenchMention[];
    /** 全部可见消息的未读数，不受作者筛选和分页影响。 */
    unreadCount: number;
    nextCursor?: string;
    hasMore: boolean;
}

export const WORKBENCH_MENTIONS_PAGE_SIZE = 30;

export async function fetchWorkbenchMentions(author: WorkbenchMessageFilter, cursor?: string): Promise<WorkbenchMentionsResponse> {
    const params: Record<string, string | number> = { limit: WORKBENCH_MENTIONS_PAGE_SIZE };
    if (author !== WORKBENCH_DEFAULT_MESSAGE_FILTER) params.author = author;
    if (cursor) params.cursor = cursor;
    const { data } = await request.get<Partial<WorkbenchMentionsResponse>>('/api/workbench/mentions', { params });
    return { list: data.list ?? [], unreadCount: data.unreadCount ?? 0, nextCursor: data.nextCursor, hasMore: Boolean(data.hasMore && data.nextCursor) };
}

/** 服务端按作者筛选并游标分页；前缀 ['workbench', 'mentions'] 失效时刷新所有筛选。 */
export function useWorkbenchMentionsQuery(author: WorkbenchMessageFilter) {
    return useInfiniteQuery({
        queryKey: ['workbench', 'mentions', author] as const,
        queryFn: ({ pageParam }) => fetchWorkbenchMentions(author, pageParam),
        initialPageParam: undefined as string | undefined,
        getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.nextCursor : undefined),
    });
}

export async function markWorkbenchMentionRead(commentId: string): Promise<void> {
    await request.post(`/api/workbench/mentions/${encodeURIComponent(commentId)}/read`, {});
}

export async function patchWorkbenchWorkItem(id: string, patch: PatchWorkbenchWorkItemInput): Promise<PatchWorkbenchWorkItemResponse> {
    const { data } = await request.patch<PatchWorkbenchWorkItemResponse>(`/api/work-items/${encodeURIComponent(id)}`, patch);
    return data;
}

// ---- 自定义分类（保存的筛选视图，个人私有）----
// 分类 = 一组筛选条件 + 名字，按规则现算。系统分类(待办/已办)不可隐藏/删除，仅保留排序扩展；自定义分类可增删改。
// 系统分类的 id 即 builtinKey（如 'todo'）。
export interface WorkView {
    id: string;
    surface: string;
    builtinKey?: string;
    name: string;
    hint?: string;
    conditions: WorkItemFilterCondition[];
    conditionLogic?: ConditionLogic;
    visible: boolean;
    sortOrder: number;
    isSystem: boolean;
}

export interface WorkViewListResponse {
    list: WorkView[];
}

export async function fetchWorkViews(surface = 'workbench'): Promise<WorkView[]> {
    const { data } = await request.get<WorkViewListResponse>('/api/workbench/views', { params: { surface } });
    return (data.list ?? []).map((v) => ({ ...v, conditions: v.conditions ?? [], conditionLogic: v.conditionLogic ?? 'and' }));
}

export function useWorkViewsQuery(surface = 'workbench') {
    return useQuery({
        queryKey: ['workbench', 'views', surface] as const,
        queryFn: () => fetchWorkViews(surface),
    });
}

export interface CreateWorkViewInput {
    surface?: string;
    name: string;
    conditions: WorkItemFilterCondition[];
    conditionLogic?: ConditionLogic;
}

export async function createWorkView(input: CreateWorkViewInput): Promise<WorkView> {
    const { data } = await request.post<WorkView>('/api/workbench/views', { surface: 'workbench', ...input });
    return data;
}

export interface UpdateWorkViewInput {
    name?: string;
    conditions?: WorkItemFilterCondition[];
    conditionLogic?: ConditionLogic;
    visible?: boolean;
    sortOrder?: number;
}

export async function updateWorkView(id: string, patch: UpdateWorkViewInput): Promise<WorkView> {
    const { data } = await request.patch<WorkView>(`/api/workbench/views/${encodeURIComponent(id)}`, patch);
    return data;
}

export async function deleteWorkView(id: string): Promise<void> {
    await request.delete(`/api/workbench/views/${encodeURIComponent(id)}`);
}
