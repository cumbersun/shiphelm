/**
 * @file src/api/projectDeleteQuerySync.test.ts
 * @module api
 * @description 删除项目后不重拉该项目的关联项目接口。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { syncQueriesAfterProjectDelete } from './projectDeleteQuerySync.ts';

test('does not refetch related projects for the deleted project', async () => {
    const calls: string[] = [];
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const observe = (projectId: string) => {
        const observer = new QueryObserver(queryClient, {
            queryKey: ['project-related-projects', projectId],
            queryFn: async () => {
                calls.push(projectId);
                return { list: [] };
            },
        });
        return observer.subscribe(() => undefined);
    };
    const stopDeleted = observe('deleted-project');
    const stopOther = observe('other-project');
    await queryClient.refetchQueries({ queryKey: ['project-related-projects'] });
    calls.length = 0;

    await syncQueriesAfterProjectDelete(queryClient, 'deleted-project');

    assert.deepEqual(calls, ['other-project']);
    stopDeleted();
    stopOther();
});
