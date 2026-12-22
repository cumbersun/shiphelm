/**
 * @file src/api/projectDeleteQuerySync.ts
 * @module api
 * @description 项目删除后的查询刷新：不要重拉已删除项目自己的关联项目列表。
 * @owner miquel-fe
 */
import type { QueryClient } from '@tanstack/react-query';

export async function syncQueriesAfterProjectDelete(queryClient: QueryClient, projectId: string) {
    await queryClient.cancelQueries({ queryKey: ['project-related-projects', projectId] });
    await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['projects'] }),
        queryClient.invalidateQueries({
            queryKey: ['project-related-projects'],
            predicate: (query) => query.queryKey[1] !== projectId,
        }),
    ]);
}
