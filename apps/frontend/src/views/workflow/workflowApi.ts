import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import type { WorkflowListQuery } from './workflowListQuery';
import { request } from '@/utils/request';

import type { WorkflowBindingTarget, WorkflowFormTarget, WorkflowDraft, WorkflowPublishPayload, WorkflowWritePayload } from './workflowTypes';

export interface WorkflowBusinessLineOption {
    id: string;
    name: string;
    children?: WorkflowBusinessLineOption[];
}

const workflowKeys = {
    all: ['workflows'] as const,
    detail: (workflowId?: string) => ['workflows', workflowId] as const,
};

export function useWorkflowsQuery(enabled = true) {
    return useQuery({
        queryKey: workflowKeys.all,
        enabled,
        queryFn: async () => {
            const { data } = await request.get<{ list: WorkflowDraft[] }>('/api/workflows');
            return data.list ?? [];
        },
    });
}

export interface WorkflowListPage {
    list: WorkflowDraft[];
    total: number;
    page: number;
    pageSize: number;
}

export function useWorkflowListQuery(query: WorkflowListQuery, enabled = true) {
    return useQuery({
        queryKey: ['workflows', 'list', query],
        enabled,
        placeholderData: keepPreviousData,
        queryFn: async () => {
            const { data } = await request.get<WorkflowListPage>('/api/workflows', { params: {
                page: query.page, pageSize: query.pageSize, view: query.view,
                q: query.search.trim() || undefined,
                scene: query.scene === 'all' ? undefined : query.scene,
                scopeType: query.scope === 'all' ? undefined : query.scope,
                sortBy: query.sort?.field ?? 'updatedAt', sortOrder: query.sort?.direction ?? 'desc',
            } });
            return data;
        },
    });
}

export function useWorkflowDetailQuery(workflowId?: string, enabled = true) {
    return useQuery({
        queryKey: workflowKeys.detail(workflowId),
        enabled: Boolean(workflowId) && enabled,
        queryFn: async () => {
            const { data } = await request.get<WorkflowDraft>(`/api/workflows/${workflowId}`);
            return data;
        },
    });
}

export function useWorkflowBindingTargetsQuery() {
    return useQuery({
        queryKey: ['workflows', 'binding-targets'],
        queryFn: async () => {
            const { data } = await request.get<{ list: WorkflowBindingTarget[] }>('/api/workflows/binding-targets');
            return data.list ?? [];
        },
    });
}

export function useWorkflowBusinessLinesQuery(enabled = true) {
    return useQuery({
        queryKey: ['workflows', 'business-lines'],
        enabled,
        queryFn: async () => {
            const { data } = await request.get<{ list: WorkflowBusinessLineOption[] }>('/api/workflows/business-lines');
            return data.list ?? [];
        },
    });
}

export function useCreateWorkflowMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (payload: WorkflowWritePayload) => {
            const { data } = await request.post<WorkflowDraft>('/api/workflows', payload);
            return data;
        },
        onSuccess: (workflow) => {
            queryClient.setQueryData(workflowKeys.detail(workflow.id), workflow);
            void queryClient.invalidateQueries({ queryKey: workflowKeys.all });
        },
    });
}

export function useUpdateWorkflowMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ workflowId, payload }: { workflowId: string; payload: WorkflowWritePayload }) => {
            const { data } = await request.put<WorkflowDraft>(`/api/workflows/${workflowId}`, payload);
            return data;
        },
        onSuccess: (workflow) => {
            queryClient.setQueryData(workflowKeys.detail(workflow.id), workflow);
            void queryClient.invalidateQueries({ queryKey: workflowKeys.all });
        },
    });
}

export function usePublishWorkflowMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ workflowId, payload }: { workflowId: string; payload: WorkflowPublishPayload }) => {
            const { data } = await request.post<WorkflowDraft>(`/api/workflows/${workflowId}/publish`, payload, { skipErrorToast: true });
            return data;
        },
        onSuccess: (workflow) => {
            queryClient.setQueryData(workflowKeys.detail(workflow.id), workflow);
            void queryClient.invalidateQueries({ queryKey: workflowKeys.all });
        },
    });
}

export function useDeleteWorkflowMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (workflowId: string) => {
            const { data } = await request.delete<{ id: string }>(`/api/workflows/${workflowId}`);
            return data;
        },
        onSuccess: async (_result, workflowId) => {
            queryClient.removeQueries({ queryKey: workflowKeys.detail(workflowId) });
            await queryClient.invalidateQueries({ queryKey: workflowKeys.all });
        },
    });
}

export function useSetWorkflowFavoriteMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, favorite }: { id: string; favorite: boolean }) => {
            const response = favorite
                ? await request.put<{ workflowId: string; isFavorited: boolean; favoriteCount: number }>(`/api/user/workflow-favorites/${id}`)
                : await request.delete<{ workflowId: string; isFavorited: boolean; favoriteCount: number }>(`/api/user/workflow-favorites/${id}`);
            return response.data;
        },
        onMutate: async ({ id, favorite }) => {
            await queryClient.cancelQueries({ queryKey: workflowKeys.all });
            const previous = queryClient.getQueryData<WorkflowDraft[]>(workflowKeys.all);
            queryClient.setQueryData<WorkflowDraft[]>(workflowKeys.all, (current) => current?.map((workflow) => workflow.id === id ? {
                ...workflow,
                isFavorited: favorite,
                favoriteCount: Math.max(0, (workflow.favoriteCount ?? 0) + (favorite ? 1 : -1)),
            } : workflow));
            const previousPages = queryClient.getQueriesData<WorkflowListPage>({ queryKey: ['workflows', 'list'] });
            queryClient.setQueriesData<WorkflowListPage>({ queryKey: ['workflows', 'list'] }, (current) => current ? {
                ...current, list: current.list.map((workflow) => workflow.id === id ? {
                    ...workflow, isFavorited: favorite,
                    favoriteCount: Math.max(0, workflow.favoriteCount + (workflow.isFavorited === favorite ? 0 : favorite ? 1 : -1)),
                } : workflow),
            } : current);
            return { previous, previousPages };
        },
        onError: (_error, _variables, context) => {
            queryClient.setQueryData(workflowKeys.all, context?.previous);
            context?.previousPages.forEach(([key, value]) => queryClient.setQueryData(key, value));
        },
        onSuccess: (state) => {
            queryClient.setQueryData<WorkflowDraft[]>(workflowKeys.all, (current) => current?.map((workflow) => workflow.id === state.workflowId
                ? { ...workflow, isFavorited: state.isFavorited, favoriteCount: state.favoriteCount }
                : workflow));
        },
        onSettled: () => { void queryClient.invalidateQueries({ queryKey: ['workflows', 'list'] }); },
    });
}

// 字段目录由后端维护，与保存/发布时的映射校验使用同一来源。
export function useWorkflowFormFieldsQuery() {
    return useQuery({
        queryKey: ['workflows', 'form-fields'],
        queryFn: async () => {
            const { data } = await request.get<{ list: WorkflowFormTarget[] }>('/api/workflows/form-fields');
            return data.list;
        },
        staleTime: 60_000,
    });
}
