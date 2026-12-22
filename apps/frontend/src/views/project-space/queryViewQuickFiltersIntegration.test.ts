import { expect, it } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { buildQueryEntityGroupsRequest, buildQueryEntitySearchRequest } from './requirementManagementQueryAdapter';
import { clearQueryViewCachesOnDelete, composeQueryViewQuickFilterConfig, queryViewDetailQueryKey, queryViewQuickFilterQueryKey } from './queryViewQuickFilterModel';
import type { EntityFieldDef, EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes';

// Behavioral coverage replaces source-string assertions about the former modal/tab layout.
it.each(['AND', 'OR'])('normal and grouped requests use the same %s quick filter without mutating saved conditions', combineLogic => {
    const fields: EntityFieldDef[] = [{ key: 'status', label: '状态', type: 'enum', operators: ['eq'], groupable: true }];
    const base: EntityViewConfig = { groupBy: ['status'], filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'pending' }] } };
    const snapshot = JSON.stringify(base);
    const config = composeQueryViewQuickFilterConfig(base, { combineLogic, filter: { field: 'status', operator: 'equals', value: 'done' } });
    const normal = buildQueryEntitySearchRequest('requirement', { config, spaceIds: ['space-a'], page: 1, pageSize: 20 }, fields);
    const grouped = buildQueryEntityGroupsRequest('requirement', { config, spaceIds: ['space-a'] }, fields);
    expect(normal.request.filter).toEqual(grouped.request.filter);
    expect(JSON.stringify(normal.request.filter)).toContain('pending');
    expect(JSON.stringify(normal.request.filter)).toContain('done');
    expect(config.filter?.logic).toBe(combineLogic.toLowerCase());
    expect(JSON.stringify(base)).toBe(snapshot);
    expect(composeQueryViewQuickFilterConfig(base, undefined)).toBe(base);
});
it('removing a view clears its detail and quick-filter caches without touching another view', async () => {
    const client = new QueryClient();
    client.setQueryData(queryViewDetailQueryKey('view-a'), { id: 'view-a' });
    client.setQueryData(queryViewQuickFilterQueryKey('view-a'), [{ id: 'q1' }]);
    client.setQueryData(queryViewDetailQueryKey('view-b'), { id: 'view-b' });
    await clearQueryViewCachesOnDelete(client, 'view-a');
    expect(client.getQueryData(queryViewDetailQueryKey('view-a'))).toBeUndefined();
    expect(client.getQueryData(queryViewQuickFilterQueryKey('view-a'))).toBeUndefined();
    expect(client.getQueryData(queryViewDetailQueryKey('view-b'))).toEqual({ id: 'view-b' });
    client.clear();
});
