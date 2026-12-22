import type { QueryClient } from '@tanstack/react-query';
export interface TaskRefreshOptions { throwOnError?: boolean; }
export async function invalidateTaskQueries(client: QueryClient, deletedTaskId?: string, options?: TaskRefreshOptions) {
    await Promise.all(['independent-tasks', 'workbench', 'schedule-calendar'].map(key => client.invalidateQueries({ queryKey: [key], predicate: query => !deletedTaskId || key !== 'independent-tasks' || query.queryKey[3] !== deletedTaskId }, options)));
}
