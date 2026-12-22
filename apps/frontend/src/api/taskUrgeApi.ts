import { trackUsage, usageId } from '@/lib/analytics/usage';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { showNotification } from '@gate/gate-ui';
import { request } from '@/utils/request';

export async function fetchUrgedWorkItemIds(requirementId: string): Promise<string[]> {
    const { data } = await request.get<{ workItemIds?: string[] }>(
        `/api/requirements/${encodeURIComponent(requirementId)}/task-urges`,
        { skipErrorToast: true },
    );
    return data?.workItemIds ?? [];
}

export async function createTaskUrge(workItemId: string): Promise<void> {
    await request.post(`/api/work-items/${encodeURIComponent(workItemId)}/urges`, {});
}

export function useTaskUrges(requirementId: string | undefined, surface = 'requirement_detail') {
    const queryClient = useQueryClient();
    const query = useQuery({
        queryKey: ['task-urges', requirementId],
        enabled: Boolean(requirementId),
        queryFn: () => fetchUrgedWorkItemIds(requirementId!),
    });
    const mutation = useMutation({
        mutationFn: createTaskUrge,
        onSuccess: async () => {
            await queryClient.invalidateQueries({ queryKey: ['task-urges', requirementId] });
            await queryClient.invalidateQueries({ queryKey: ['workbench', 'mentions'] });
        },
    });
    return {
        ids: new Set(query.data ?? []),
        pendingId: mutation.isPending ? mutation.variables : undefined,
        urge: async (workItemId: string) => {
            const dims = { attempt_id: usageId(), work_item_id: workItemId, surface,
                prior_state: query.isSuccess ? (query.data.includes(workItemId) ? 'reminded' : 'first') : 'unknown' };
            trackUsage('urge_submit', dims);
            try {
                await mutation.mutateAsync(workItemId);
            } catch (error) {
                trackUsage('urge_result', { ...dims, result: 'fail' });
                throw error;
            }
            trackUsage('urge_result', { ...dims, result: 'success' });
            showNotification({ type: 'success', message: '已通知任务负责人' });
        },
    };
}
