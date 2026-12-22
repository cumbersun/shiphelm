import { useQuery, useInfiniteQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';
import type { RequirementsPageQuery, RequirementsPageResponse, RequirementsListSummary } from '@/types/requirementList';
import type { Requirement } from '@/types/requirementWorkflow';
import type { ProjectsResponse } from '@/api/requirementApi';

export interface MyNodesDayCount {
    date: string;   // YYYY-MM-DD
    count: number;
}

export interface MyNodesWeeklyResp {
    days: MyNodesDayCount[];
    weekTotal: number;
}

/** 工作台日历：当前用户参与的需求节点 */
export interface MyNodeCalendarItem {
    requirementId: string;
    requirementTitle: string;
    cardId: string;
    nodeTitle: string;
    status: string;
    statusText: string;
    plannedStartAt?: number | null;
    plannedEndAt?: number | null;
}

export interface MyNodeCalendarResponse {
    list: MyNodeCalendarItem[];
}

export async function fetchMyNodeCalendar(): Promise<MyNodeCalendarResponse> {
    const { data } = await request.get<MyNodeCalendarResponse>('/api/requirements/my-nodes/calendar');
    return data;
}

export function useMyNodeCalendarQuery() {
    return useQuery({
        queryKey: ['my-node-calendar'],
        queryFn: fetchMyNodeCalendar,
        staleTime: 0,
        refetchOnMount: 'always',
        refetchOnWindowFocus: true,
    });
}

/** 工作台动态：与我相关的需求/节点变动 */
export interface MyActivityFeedItem {
    id: string;
    eventType: string;
    actorUserId?: string;
    actorName: string;
    isSelf: boolean;
    actionText: string;
    requirementId: string;
    requirementTitle: string;
    nodeCode?: string;
    nodeTitle?: string;
    status?: string;
    statusText?: string;
    updatedAt: number;
}

export interface MyActivityFeedResponse {
    list: MyActivityFeedItem[];
    total: number;
    page: number;
    pageSize: number;
}

export type MyActivityFeedScope = 'all' | 'self' | 'others';
export type MyActivityFeedSort = 'desc' | 'asc';
export type MyActivityFeedEventType =
    | 'all'
    | 'requirement_created'
    | 'requirement_updated'
    | 'node_completed'
    | 'node_updated';

export interface MyActivityFeedFilters {
    scope: MyActivityFeedScope;
    eventType: MyActivityFeedEventType;
    withNode: boolean;
    keyword: string;
    sort: MyActivityFeedSort;
}

export async function fetchMyActivityFeed(
    page = 1,
    pageSize = 30,
    filters?: Partial<MyActivityFeedFilters>,
): Promise<MyActivityFeedResponse> {
    const sp = new URLSearchParams();
    sp.set('page', String(page));
    sp.set('pageSize', String(pageSize));
    if (filters?.scope && filters.scope !== 'all') sp.set('scope', filters.scope);
    if (filters?.eventType && filters.eventType !== 'all') sp.set('eventType', filters.eventType);
    if (filters?.withNode) sp.set('withNode', '1');
    const kw = filters?.keyword?.trim();
    if (kw) sp.set('keyword', kw);
    if (filters?.sort) sp.set('sort', filters.sort);
    const { data } = await request.get<MyActivityFeedResponse>(`/api/requirements/my-activity?${sp.toString()}`);
    return data;
}

/**
 * 服务端筛选 + 分页的动态流。改用 useInfiniteQuery 按页追加，避免「整列表重拉」与 100 条单次上限卡死；
 * total 为服务端筛选后的总数，hasNextPage 据此判断。
 */
export function useMyActivityFeedQuery(pageSize: number, filters: MyActivityFeedFilters) {
    return useInfiniteQuery({
        queryKey: ['my-activity-feed', pageSize, filters],
        queryFn: ({ pageParam = 1 }) => fetchMyActivityFeed(pageParam, pageSize, filters),
        initialPageParam: 1,
        getNextPageParam: (lastPage, allPages) => {
            const loaded = allPages.reduce((sum, p) => sum + p.list.length, 0);
            return loaded < lastPage.total ? allPages.length + 1 : undefined;
        },
        staleTime: 10_000,
        refetchOnWindowFocus: true,
    });
}

// ─── 工作台「我的需求」全量列表（含节点，前端本地筛选/分页）─────────────────

export interface WorkbenchMyRequirement extends Requirement {
    myNodes: MyNodeCalendarItem[];
}

export interface WorkbenchMyRequirementsResponse {
    list: WorkbenchMyRequirement[];
    summary: RequirementsListSummary;
}

export async function fetchWorkbenchMyRequirements(): Promise<WorkbenchMyRequirementsResponse> {
    const { data } = await request.get<WorkbenchMyRequirementsResponse>('/api/workbench/my-requirements');
    return data;
}

export function useWorkbenchMyRequirementsQuery(enabled = true) {
    return useQuery({
        queryKey: ['workbench-my-requirements'],
        queryFn: fetchWorkbenchMyRequirements,
        staleTime: 0,
        refetchOnMount: 'always',
        refetchOnWindowFocus: true,
        enabled,
    });
}

// ─── 工作台专用需求列表（服务端分页，保留供其他场景）─────────────────────────

export interface WorkbenchRequirementsQuery {
    page: number;
    pageSize?: number;
    mine?: boolean;
    title?: string;
    projectId?: string;
    spaceId?: string;
    businessId?: string;
    status?: string;
    currentPhaseCode?: string;
    priority?: string;
    priorityOrder?: 'asc' | 'desc';
}

export async function fetchWorkbenchRequirements(query: WorkbenchRequirementsQuery): Promise<RequirementsPageResponse> {
    const sp = new URLSearchParams();
    sp.set('page', String(query.page));
    sp.set('pageSize', String(query.pageSize ?? 5));
    if (query.mine) sp.set('mine', '1');
    if (query.title) sp.set('title', query.title);
    if (query.projectId) sp.set('projectId', query.projectId);
    if (query.spaceId) sp.set('spaceId', query.spaceId);
    if (query.businessId) sp.set('businessId', query.businessId);
    if (query.status) sp.set('status', query.status);
    if (query.currentPhaseCode) sp.set('currentPhaseCode', query.currentPhaseCode);
    if (query.priority) sp.set('priority', query.priority);
    if (query.priorityOrder) sp.set('priorityOrder', query.priorityOrder);
    const { data } = await request.get<RequirementsPageResponse>(`/api/workbench/requirements?${sp.toString()}`);
    return data;
}

export function useWorkbenchRequirementsInfiniteQuery(
    query: Omit<WorkbenchRequirementsQuery, 'page'>,
    enabled = true,
) {
    return useInfiniteQuery({
        queryKey: ['workbench-kanban', query],
        queryFn: ({ pageParam }) => fetchWorkbenchRequirements({ ...query, page: pageParam as number }),
        initialPageParam: 1,
        getNextPageParam: (lastPage) => lastPage.hasMore ? lastPage.page + 1 : undefined,
        enabled,
    });
}

/** 分页拉取需求列表，专供工作台使用 */
export async function fetchDashboardRequirements(query: RequirementsPageQuery): Promise<RequirementsPageResponse> {
    const sp = new URLSearchParams();
    sp.set('page', String(query.page));
    sp.set('pageSize', String(query.pageSize));
    if (query.mine) sp.set('mine', '1');
    if (query.title) sp.set('title', query.title);
    if (query.projectName) sp.set('projectName', query.projectName);
    if (query.projectId) sp.set('projectId', query.projectId);
    if (query.availableForProject) sp.set('available_for_project', query.availableForProject);
    if (query.spaceId) sp.set('spaceId', query.spaceId);
    if (query.status) sp.set('status', query.status);
    if (query.sortField) sp.set('sortField', query.sortField);
    if (query.sortOrder) sp.set('sortOrder', query.sortOrder);
    if (query.scope) sp.set('scope', query.scope);
    const { data } = await request.get<RequirementsPageResponse>(`/api/requirements?${sp.toString()}`);
    return data;
}

export async function fetchRequirementsSummary(spaceId?: string): Promise<RequirementsListSummary> {
    const sp = new URLSearchParams();
    if (spaceId) sp.set('spaceId', spaceId);
    const qs = sp.toString();
    const { data } = await request.get<RequirementsListSummary>(`/api/requirements/summary${qs ? `?${qs}` : ''}`);
    return data;
}

/** 获取当前用户过去 7 天每日完成节点数 */
export function useMyNodesWeeklyQuery() {
    return useQuery({
        queryKey: ['my-nodes-weekly'],
        queryFn: async () => (await request.get<MyNodesWeeklyResp>('/api/requirements/my-nodes/weekly')).data,
        staleTime: 5 * 60 * 1000,
    });
}

/** 获取项目列表，专供工作台筛选使用 */
export function useDashboardProjectsQuery(spaceId?: string | null, enabled = true) {
    return useQuery({
        queryKey: ['dashboard-projects', spaceId ?? null],
        queryFn: async () => {
            const sp = new URLSearchParams();
            if (spaceId) sp.set('spaceId', spaceId);
            const { data } = await request.get<ProjectsResponse>(`/api/projects?${sp.toString()}`);
            return data;
        },
        enabled,
    });
}
