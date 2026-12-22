import assert from 'node:assert/strict';
import { test } from 'vitest';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import { loadQueryEntityMetadata } from './requirementManagementQueryAdapter';

const schema: QueryPlatformSchema = {
    entity: 'bug',
    fieldGroups: [{ dataType: 'enum', displayName: '选择', fields: [{
        key: 'requirement', label: '关联需求', dataType: 'enum',
        capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] },
        valueProvider: {
            endpoint: '/api/requirements?spaceId={spaceId}&title={title}',
            optionMapping: { listPath: '$.data.list[*]', valuePath: 'id', displayNamePath: 'title' },
        },
    }] }],
};

async function metadataWith(fetchOptions: (endpoint: string) => Promise<unknown>, source = schema) {
    return loadQueryEntityMetadata('bug', 'space-a', {
        fetchSchema: async () => source,
        fetchOptions,
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
}

test('preserves pagination and caches independently by keyword and page while retaining the array-only call', async () => {
    const requests: URL[] = [];
    const metadata = await metadataWith(async (endpoint) => {
        const url = new URL(endpoint, 'http://localhost');
        requests.push(url);
        const page = Number(url.searchParams.get('page') || 1);
        const keyword = url.searchParams.get('title');
        return { list: [{ id: `${keyword}-${page}`, title: `${keyword} ${page}` }], hasMore: page < 2 };
    });
    const first = await metadata.loadFieldOptions('requirement', '  闲钱宝  ', 1);
    assert.ok(!Array.isArray(first));
    assert.deepEqual(first, { options: [{ value: '闲钱宝-1', label: '闲钱宝 1', children: undefined }], hasMore: true });
    assert.deepEqual(await metadata.loadFieldOptions('requirement', '闲钱宝'), first.options);
    const second = await metadata.loadFieldOptions('requirement', '闲钱宝', 2);
    assert.deepEqual(second, { options: [{ value: '闲钱宝-2', label: '闲钱宝 2', children: undefined }], hasMore: false });
    assert.deepEqual(await metadata.loadFieldOptions('requirement', ' 闲钱宝 ', 2), second);
    await metadata.loadFieldOptions('requirement', '登录', 1);
    assert.equal(requests.length, 3);
    assert.deepEqual(requests.map((url) => [url.searchParams.get('spaceId'), url.searchParams.get('title'), url.searchParams.get('page') || '1']), [
        ['space-a', '闲钱宝', '1'], ['space-a', '闲钱宝', '2'], ['space-a', '登录', '1'],
    ]);
});

test('reads wrapped pagination and replaces an existing page parameter without losing search or space', async () => {
    let requested: URL | undefined;
    const pagedSchema = structuredClone(schema);
    pagedSchema.fieldGroups[0].fields[0].valueProvider!.endpoint += '&page=1';
    const metadata = await metadataWith(async (endpoint) => {
        requested = new URL(endpoint, 'http://localhost');
        return { data: { list: [{ id: 'req-11', title: '需求 11' }], hasMore: true } };
    }, pagedSchema);
    assert.deepEqual(await metadata.loadFieldOptions('requirement', '登录', 2), {
        options: [{ value: 'req-11', label: '需求 11', children: undefined }], hasMore: true,
    });
    assert.deepEqual(requested?.searchParams.getAll('page'), ['2']);
    assert.equal(requested?.searchParams.get('spaceId'), 'space-a');
    assert.equal(requested?.searchParams.get('title'), '登录');
});

test('uses total and page size when hasMore is absent and stops for unpaginated options', async () => {
    for (const [pagination, expected] of [
        [{ total: 28, pageSize: 10 }, true],
        [{ total: 20, pageSize: 10 }, false],
        [{ pagination: { total: 28, pageSize: 10, hasMore: true } }, true],
        [{ total: 28, pageSize: 10, hasMore: false }, false],
        [{}, false],
    ] as const) {
        const metadata = await metadataWith(async () => ({ list: [{ id: 'req-11', title: '需求 11' }], ...pagination }));
        const result = await metadata.loadFieldOptions('requirement', '', 2);
        assert.ok(!Array.isArray(result));
        assert.equal(result.hasMore, expected);
    }
});

test('failed page loads can be retried instead of caching an empty final page', async () => {
    let attempts = 0;
    const failure = new Error('network unavailable');
    const metadata = await metadataWith(async () => {
        attempts += 1;
        if (attempts === 1) throw failure;
        return { list: [{ id: 'req-11', title: '需求 11' }], hasMore: false };
    });
    await assert.rejects(() => metadata.loadFieldOptions('requirement', '', 2), failure);
    const result = await metadata.loadFieldOptions('requirement', '', 2);
    assert.ok(!Array.isArray(result));
    assert.equal(result.options[0]?.value, 'req-11');
    assert.equal(attempts, 2);
});
