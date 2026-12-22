import assert from 'node:assert/strict';
import test from 'node:test';
import { QueryClient } from '@tanstack/react-query';
import { invalidateViewManagement } from './viewManagementCache';

for (const folderChange of [false, true]) {
    test(`mutation invalidation stays in its user/space and refreshes inherited permissions: folder=${folderChange}`, async () => {
        const client = new QueryClient();
        const keys = {
            list: ['view-management-list', 's', 'u', 0],
            oldList: ['view-management-list', 's', 'u', 1],
            foreignList: ['view-management-list', 'other', 'u', 0],
            foreignUser: ['view-management-list', 's', 'other', 0],
            catalog: ['view-management-catalog', 's', 'u'],
            foreignCatalog: ['view-management-catalog', 'other', 'u'],
            detail: ['query-view-detail', 'view'],
            sibling: ['query-view-detail', 'sibling'],
            foreignDetail: ['query-view-detail', 'foreign'],
            spaces: ['query-view-detail', 'spaces'],
        };
        for (const [name, key] of Object.entries(keys)) client.setQueryData(key, { spaceId: name === 'foreignDetail' ? 'other' : 's' });
        // The spaces directory is not a view DTO and must never be refreshed by a view mutation.
        client.setQueryData(keys.spaces, { list: [] });
        await invalidateViewManagement(client, { spaceId: 's', currentUserId: 'u' }, ['view', 'sibling'], folderChange ? undefined : { viewId: 'view' });
        for (const [name, key] of Object.entries(keys)) {
            const expected = ['list', 'oldList', 'catalog', 'detail'].includes(name) || (folderChange && name === 'sibling');
            assert.equal(client.getQueryState(key)?.isInvalidated, expected, name);
        }
        client.clear();
    });
}
