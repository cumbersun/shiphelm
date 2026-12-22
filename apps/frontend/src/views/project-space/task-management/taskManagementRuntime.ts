import { invalidateTaskQueries, type TaskRefreshOptions } from './taskManagementCache';
import { useMemo } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { TaskContext } from './taskManagementModel';
export const taskMockEnabled = import.meta.env.DEV && import.meta.env.VITE_ENABLE_TASK_MANAGEMENT_MOCK === 'true';
const gatewayPromise = taskMockEnabled
    ? import('./taskManagementFake').then(module => module.createTaskFake())
    : import('./missionTaskGateway').then(module => module.createMissionTaskGateway());
export const getTaskGateway = () => gatewayPromise;
export function useTaskContext(spaceId?: string | null): TaskContext {
    const user = useCurrentUserStore(state => state.user);
    return useMemo(() => ({ spaceId: spaceId ?? '', userId: user?.userId ?? '', userName: user?.username ?? '', admin: user?.is_super_admin || user?.admin_space_ids?.includes(spaceId ?? '') || user?.owner_space_ids?.includes(spaceId ?? '') }), [spaceId, user]);
}
export function useTaskOptions(context: TaskContext) {
    return useQuery({ queryKey: ['independent-tasks', context.spaceId, context.userId, 'options'], queryFn: async () => (await getTaskGateway()).options(context), enabled: Boolean(context.spaceId && context.userId) });
}
export function useIndependentTasks(context: TaskContext, enabled = true) {
    return useQuery({ queryKey: ['independent-tasks', context.spaceId, context.userId, 'list'], queryFn: async () => (await getTaskGateway()).list(context), enabled: enabled && Boolean(context.spaceId && context.userId) });
}
export function useRefreshTasks() {
    const client = useQueryClient();
    return async (deletedTaskId?: string, options?: TaskRefreshOptions) => {
        await invalidateTaskQueries(client, deletedTaskId, options);
        window.dispatchEvent(new Event('aicp:list-refresh'));
    };
}
