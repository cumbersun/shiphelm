import { useMutation, useQuery, useQueryClient, type UseQueryOptions } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type IterationType = 'week' | 'biweek';
export type IterationSource = 'manual' | 'auto' | string;

export interface IterationCreator {
    id: string;
    userKey?: string;
    username: string;
    avatarUrl?: string;
    department?: string;
}

export interface IterationDTO {
    id?: string;
    year: number;
    sequence: number;
    name: string;
    iterationType: IterationType;
    startDate: string;
    endDate: string;
    source?: IterationSource;
    createdBy?: string;
    creator?: IterationCreator;
}

export function formatIterationName(iteration: Pick<IterationDTO, 'year' | 'name'>): string {
    const name = iteration.name || '';
    const year = String(iteration.year || '').trim();
    if (!year) return name;
    if (name.startsWith(year)) return name;
    return `${year} ${name}`.trim();
}

function formatIterationOptionDate(date: string): string {
    const [, , month, day] = date.match(/^(\d{4})-(\d{2})-(\d{2})$/) ?? [];
    if (!month || !day) return date;
    return `${Number(month)}.${Number(day)}`;
}

export function formatIterationOptionLabel(iteration: Pick<IterationDTO, 'year' | 'name' | 'startDate' | 'endDate'>): string {
    const name = formatIterationName(iteration).replace(/^(\d{4})\s+/, '$1');
    return `${name}（${formatIterationOptionDate(iteration.startDate)}～${formatIterationOptionDate(iteration.endDate)}）`;
}

export interface IterationPhaseDTO {
    key: string;
    name: string;
    category: string;
    startDate: string;
    endDate: string;
    isManual?: boolean;
}

export interface IterationCalendarItem {
    iteration: IterationDTO;
    phases: IterationPhaseDTO[];
}

export interface IterationCalendarListQuery {
    from?: string;
    to?: string;
}

export interface IterationCalendarListResponse {
    list: IterationCalendarItem[];
    from: string;
    to?: string;
}

export interface IterationCalendarPreviewInput {
    type: IterationType;
    startDate: string;
    count: number;
}

export interface IterationCalendarPreviewResponse {
    items: IterationCalendarItem[];
}

export interface IterationCalendarBatchInput {
    items: Array<{
        iteration: {
            iterationType: IterationType;
            startDate: string;
            endDate: string;
        };
        phases: IterationPhaseDTO[];
    }>;
}

export interface IterationCalendarBatchResponse {
    items: IterationCalendarItem[];
}

export interface IterationCalendarPatchInput {
    phases: Array<{
        key: string;
        startDate: string;
        endDate: string;
        isManual?: boolean;
    }>;
}

export interface IterationListQuery {
    year?: number;
    iterationType?: IterationType;
}

export interface IterationListResponse {
    list: IterationDTO[];
}

export interface CreateIterationInput {
    iterationType: IterationType;
    sequence: number;
    startDate: string;
    endDate: string;
}

export interface PatchIterationInput {
    sequence?: number;
    startDate?: string;
    endDate?: string;
}

function appendCalendarSearchParams(sp: URLSearchParams, query?: IterationCalendarListQuery) {
    if (!query) return;
    if (query.from) sp.set('from', query.from);
    if (query.to) sp.set('to', query.to);
}

function appendIterationSearchParams(sp: URLSearchParams, query?: IterationListQuery) {
    if (!query) return;
    if (query.year !== undefined) sp.set('year', String(query.year));
    if (query.iterationType) sp.set('iterationType', query.iterationType);
}

export function iterationCalendarsQueryKey(query?: IterationCalendarListQuery) {
    return ['iteration-calendars', query?.from, query?.to] as const;
}

export function iterationsQueryKey(query?: IterationListQuery) {
    return ['iterations', query?.year, query?.iterationType] as const;
}

export async function fetchIterationCalendars(query?: IterationCalendarListQuery): Promise<IterationCalendarListResponse> {
    const sp = new URLSearchParams();
    appendCalendarSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<IterationCalendarListResponse>(
        qs ? `/api/iteration-calendars?${qs}` : '/api/iteration-calendars',
    );
    return {
        list: data.list ?? [],
        from: data.from,
        to: data.to,
    };
}

export async function previewIterationCalendars(input: IterationCalendarPreviewInput): Promise<IterationCalendarPreviewResponse> {
    const { data } = await request.post<IterationCalendarPreviewResponse>('/api/iteration-calendars/preview', input);
    return {
        items: data.items ?? [],
    };
}

export async function batchCreateIterationCalendars(input: IterationCalendarBatchInput): Promise<IterationCalendarBatchResponse> {
    const { data } = await request.post<IterationCalendarBatchResponse>('/api/iteration-calendars/batch', input);
    return {
        items: data.items ?? [],
    };
}

export async function patchIterationCalendar(iterationId: string, input: IterationCalendarPatchInput): Promise<IterationCalendarItem> {
    const { data } = await request.patch<IterationCalendarItem>(`/api/iteration-calendars/${iterationId}`, input);
    return data;
}

export async function fetchIterations(query?: IterationListQuery): Promise<IterationListResponse> {
    const sp = new URLSearchParams();
    appendIterationSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<IterationListResponse>(
        qs ? `/api/iterations?${qs}` : '/api/iterations',
    );
    return {
        list: data.list ?? [],
    };
}

export async function createIteration(input: CreateIterationInput): Promise<IterationDTO> {
    const { data } = await request.post<IterationDTO>('/api/iterations', input);
    return data;
}

export async function patchIteration(id: string, input: PatchIterationInput): Promise<IterationDTO> {
    const { data } = await request.patch<IterationDTO>(`/api/iterations/${id}`, input);
    return data;
}

export async function deleteIteration(id: string): Promise<{ id: string }> {
    const { data } = await request.delete<{ id: string }>(`/api/iterations/${id}`);
    return data;
}

export function useIterationCalendarsQuery(query?: IterationCalendarListQuery, enabled = true) {
    return useQuery({
        queryKey: iterationCalendarsQueryKey(query),
        queryFn: () => fetchIterationCalendars(query),
        enabled,
    });
}

export function useIterationCalendarPreviewMutation() {
    return useMutation({
        mutationFn: previewIterationCalendars,
    });
}

export function useBatchCreateIterationCalendarsMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: batchCreateIterationCalendars,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['iteration-calendars'] });
            void queryClient.invalidateQueries({ queryKey: ['iterations'] });
        },
    });
}

export function usePatchIterationCalendarMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ iterationId, input }: { iterationId: string; input: IterationCalendarPatchInput }) => patchIterationCalendar(iterationId, input),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['iteration-calendars'] });
            void queryClient.invalidateQueries({ queryKey: ['iterations'] });
        },
    });
}

export function useIterationsQuery(
    query?: IterationListQuery,
    options?: Omit<UseQueryOptions<IterationListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: iterationsQueryKey(query),
        queryFn: () => fetchIterations(query),
        ...options,
        enabled: options?.enabled ?? true,
    });
}

export function useCreateIterationMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: createIteration,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['iteration-calendars'] });
            void queryClient.invalidateQueries({ queryKey: ['iterations'] });
        },
    });
}

export function usePatchIterationMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, input }: { id: string; input: PatchIterationInput }) => patchIteration(id, input),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['iteration-calendars'] });
            void queryClient.invalidateQueries({ queryKey: ['iterations'] });
        },
    });
}

export function useDeleteIterationMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: deleteIteration,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['iteration-calendars'] });
            void queryClient.invalidateQueries({ queryKey: ['iterations'] });
        },
    });
}
