import {
    useMutation,
    useQuery,
    useQueryClient,
    type UseQueryOptions,
} from '@tanstack/react-query';
import { request } from '@/utils/request';
import { setScheduleViewPin } from './scheduleCalendarPin';

export type ScheduleViewVisibility = 'all' | 'custom';
export type ScheduleTaskScope = 'all' | 'completed' | 'in_progress';

export interface ScheduleViewFilter {
    timeRangeStart?: string;
    timeRangeEnd?: string;
    scopePersonIds?: string[];
    scopeGroupIds?: string[];
}

export interface ScheduleViewPerson {
    id: string;
    name?: string;
    username: string;
    userKey?: string;
    avatarUrl?: string;
    department?: string;
}

export interface ScheduleViewGroup {
    id: string;
    name: string;
    memberCount?: number;
}

export interface ScheduleView {
    id: string;
    name: string;
    entity: 'schedule' | string;
    scope: 'space' | string;
    visibility: ScheduleViewVisibility;
    spaceId?: string;
    creatorId?: string;
    creatorName?: string;
    creatorAvatarUrl?: string;
    createdBy?: string;
    created_by?: string;
    createdAt?: string | number;
    updatedAt?: string | number;
    isPinned?: boolean;
    pinnedAt?: string | number;
    enableWrite?: boolean;
    filter?: ScheduleViewFilter;
    filterData?: {
        scopePerson?: ScheduleViewPerson[];
        scopeGroup?: ScheduleViewGroup[];
    };
    readUsers?: ScheduleViewPerson[];
    writeUsers?: ScheduleViewPerson[];
    readGroups?: ScheduleViewGroup[];
    writeGroups?: ScheduleViewGroup[];
}

type RawScheduleView = ScheduleView & {
    filter?: ScheduleViewFilter | string | null;
};

export interface ScheduleViewListParams {
    spaceId?: string;
    tab?: 'all' | 'mine';
    keyword?: string;
    page?: number;
    pageSize?: number;
}

export interface ScheduleViewListResponse {
    list: ScheduleView[];
    pinnedViews: ScheduleView[];
    total: number;
    page?: number;
    pageSize?: number;
}

export interface CreateScheduleViewInput {
    name: string;
    spaceId: string;
    visibility?: ScheduleViewVisibility;
    filter?: ScheduleViewFilter;
    readUserIds?: string[];
    writeUserIds?: string[];
    readGroupIds?: string[];
    writeGroupIds?: string[];
}

export type UpdateScheduleViewInput = Partial<Omit<CreateScheduleViewInput, 'spaceId'>>;

export interface ScheduleTask {
    workItemId: string;
    title: string;
    node?: string;
    plannedStart?: string;
    plannedEnd?: string;
    status?: string;
    estimateDays?: number;
}

export interface ScheduleDemand {
    requirementId: string;
    title: string;
    canView?: boolean;
    status?: string;
    phase?: string;
    plannedStart?: string;
    plannedEnd?: string;
    totalEstimateDays?: number;
    tasks?: ScheduleTask[];
}

export interface ScheduleUnscheduledDemand {
    requirementId: string;
    title: string;
    canView?: boolean;
    status?: string;
    phase?: string;
    statusText?: string;
    totalEstimateDays?: number;
    tasks?: ScheduleTask[];
}

export interface ScheduleBug {
    bugId: string;
    bugNo?: string;
    title: string;
    status?: string;
    reporterName?: string;
    reporterAvatarUrl?: string;
}

export interface ScheduleMission {
    missionId: string;
    missionNo?: string;
    title: string;
    priority?: string;
    status?: string;
    plannedStart?: string;
    plannedEnd?: string;
}

export interface SchedulePerson {
    userId: string;
    username: string;
    userKey?: string;
    avatarUrl?: string;
    department?: string;
    scheduledCount?: number;
    unscheduledCount?: number;
    openBugCount?: number;
    demands?: ScheduleDemand[];
    unscheduledDemands?: ScheduleUnscheduledDemand[];
    bugs?: ScheduleBug[];
    missions?: ScheduleMission[];
}

export interface ScheduleData {
    people: SchedulePerson[];
}

export interface ScheduleDataQueryParams {
    spaceId?: string;
    keyword?: string;
    startDate?: string;
    endDate?: string;
    userIds?: string[];
    groupIds?: string[];
    includeCompleted?: boolean;
}

type ScheduleFilterNode = {
    logic?: 'and' | 'or';
    children?: ScheduleFilterNode[];
    field?: string;
    operator?: string;
    value?: unknown;
};

interface ScheduleSearchResponse {
    items?: Array<{
        people?: SchedulePerson[];
    }>;
}

function normalizeScheduleView(view: RawScheduleView): ScheduleView {
    const rawView = view as ScheduleView & { creator?: ScheduleViewPerson };
    let filter: ScheduleViewFilter = {};
    if (typeof view.filter === 'string') {
        try {
            filter = JSON.parse(view.filter) as ScheduleViewFilter;
        } catch {
            filter = {};
        }
    } else if (view.filter && typeof view.filter === 'object') {
        filter = view.filter;
    }
    return {
        ...view,
        creatorName: view.creatorName ?? rawView.creator?.username,
        creatorId: view.creatorId ?? view.createdBy ?? view.created_by,
        creatorAvatarUrl: view.creatorAvatarUrl ?? rawView.creator?.avatarUrl,
        filter,
    };
}

function splitEncodedIds(values: string[]) {
    return values.reduce<{ userIds: string[]; groupIds: string[] }>((acc, value) => {
        if (value.startsWith('group:')) {
            acc.groupIds.push(value.slice('group:'.length));
        } else if (value.startsWith('user:')) {
            acc.userIds.push(value.slice('user:'.length));
        }
        return acc;
    }, { userIds: [], groupIds: [] });
}

export function splitSchedulePeopleGroupValues(values: string[]) {
    return splitEncodedIds(values);
}

export function buildScheduleSearchFilter(params: ScheduleDataQueryParams): ScheduleFilterNode {
    const children: ScheduleFilterNode[] = [];
    const keyword = params.keyword?.trim();

    if (keyword) {
        children.push({ field: 'keyword', operator: 'contains', value: keyword });
    }

    const assigneeChildren: ScheduleFilterNode[] = [];
    if (params.userIds?.length) {
        assigneeChildren.push({ field: 'assignee_user', operator: 'in', value: params.userIds });
    }
    if (params.groupIds?.length) {
        assigneeChildren.push({ field: 'assignee_group', operator: 'in', value: params.groupIds });
    }
    if (assigneeChildren.length === 1) {
        children.push(assigneeChildren[0]);
    } else if (assigneeChildren.length > 1) {
        children.push({ logic: 'or', children: assigneeChildren });
    }

    if (params.startDate && params.endDate) {
        children.push({
            field: 'planned_end_at',
            operator: 'date_range_overlap',
            value: [params.startDate, params.endDate],
        });
    }

    if (!params.includeCompleted) {
        children.push({
            field: 'task_scope',
            operator: 'all_not_in',
            value: ['completed'],
        });
    }

    if (children.length === 0) return { logic: 'and', children: [] };
    if (children.length === 1) return children[0];
    return { logic: 'and', children };
}

function scheduleViewsQueryKey(params: ScheduleViewListParams) {
    return [
        'schedule-calendar',
        'views',
        params.spaceId,
        params.tab,
        params.keyword,
        params.page,
        params.pageSize,
    ] as const;
}

function scheduleDataQueryKey(params: ScheduleDataQueryParams) {
    return [
        'schedule-calendar',
        'data',
        params.spaceId,
        params.keyword,
        params.startDate,
        params.endDate,
        params.userIds?.join(','),
        params.groupIds?.join(','),
        params.includeCompleted,
    ] as const;
}

export async function fetchScheduleViews(params: ScheduleViewListParams): Promise<ScheduleViewListResponse> {
    if (!params.spaceId) return { list: [], pinnedViews: [], total: 0, page: params.page, pageSize: params.pageSize };
    const { data } = await request.get<Omit<ScheduleViewListResponse, 'pinnedViews'> & { pinnedViews?: RawScheduleView[] }>('/api/query/views', {
        params: {
            entity: 'schedule',
            spaceId: params.spaceId,
            tab: params.tab === 'mine' ? 'mine' : undefined,
            keyword: params.keyword?.trim() || undefined,
            page: params.page ?? 1,
            pageSize: params.pageSize ?? 20,
        },
    });
    const list = (data.list ?? []).map(normalizeScheduleView);
    const pinnedViews = (data.pinnedViews ?? [])
        .filter((view) => view.entity === 'schedule')
        .map(normalizeScheduleView);
    return {
        list,
        pinnedViews,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

export async function fetchScheduleView(viewId: string): Promise<ScheduleView> {
    const { data } = await request.get<ScheduleView>(`/api/query/views/${encodeURIComponent(viewId)}`);
    return normalizeScheduleView(data);
}

export async function createScheduleView(input: CreateScheduleViewInput): Promise<ScheduleView> {
    const { data } = await request.post<ScheduleView>('/api/query/views', {
        ...input,
        entity: 'schedule',
        scope: 'space',
        visibility: input.visibility ?? 'all',
        filter: input.filter ?? {},
    });
    return normalizeScheduleView(data);
}

export async function updateScheduleView(id: string, input: UpdateScheduleViewInput): Promise<ScheduleView> {
    const { data } = await request.patch<ScheduleView>(`/api/query/views/${encodeURIComponent(id)}`, input);
    return normalizeScheduleView(data);
}

export async function deleteScheduleView(id: string): Promise<void> {
    await request.delete(`/api/query/views/${encodeURIComponent(id)}`);
}

export async function fetchScheduleData(params: ScheduleDataQueryParams): Promise<ScheduleData> {
    if (!params.spaceId) return { people: [] };
    const { data } = await request.post<ScheduleSearchResponse>('/api/query/search', {
        entity: 'schedule',
        filter: buildScheduleSearchFilter(params),
        page: 1,
        pageSize: 1000,
        spaceId: params.spaceId,
    });
    return {
        people: data.items?.[0]?.people ?? [],
    };
}

export function useScheduleViewsQuery(
    params: ScheduleViewListParams,
    options?: Omit<UseQueryOptions<ScheduleViewListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: scheduleViewsQueryKey(params),
        queryFn: () => fetchScheduleViews(params),
        ...options,
        enabled: Boolean(params.spaceId) && (options?.enabled ?? true),
    });
}

export function useScheduleViewQuery(
    viewId?: string,
    options?: Omit<UseQueryOptions<ScheduleView>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: ['schedule-calendar', 'view', viewId],
        queryFn: () => fetchScheduleView(String(viewId)),
        ...options,
        enabled: Boolean(viewId) && (options?.enabled ?? true),
    });
}

export function useScheduleDataQuery(
    params: ScheduleDataQueryParams,
    options?: Omit<UseQueryOptions<ScheduleData>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: scheduleDataQueryKey(params),
        queryFn: () => fetchScheduleData(params),
        ...options,
        enabled: Boolean(params.spaceId) && (options?.enabled ?? true),
    });
}

export function useCreateScheduleViewMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: createScheduleView,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['schedule-calendar', 'views'] });
        },
    });
}

export function useUpdateScheduleViewMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, input }: { id: string; input: UpdateScheduleViewInput }) => updateScheduleView(id, input),
        onSuccess: (data) => {
            void queryClient.invalidateQueries({ queryKey: ['schedule-calendar', 'views'] });
            void queryClient.invalidateQueries({ queryKey: ['schedule-calendar', 'view', data.id] });
        },
    });
}

export function useDeleteScheduleViewMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: deleteScheduleView,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['schedule-calendar', 'views'] });
        },
    });
}

export function useSetScheduleViewPinMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, pinned }: { id: string; pinned: boolean }) => setScheduleViewPin(id, pinned),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['schedule-calendar', 'views'] });
        },
    });
}
