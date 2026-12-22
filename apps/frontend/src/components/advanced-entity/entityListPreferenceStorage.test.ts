import assert from 'node:assert/strict';
import test from 'node:test';
import {
    applyEntityListPreferences,
    buildEntityListPreferenceStorageKey,
    loadEntityListPreferences,
    saveEntityListPreferences,
} from './entityListPreferenceStorage.js';
import type { EntityColumnDef, EntityFieldDef } from './advancedEntityTypes.js';

function createMemoryStorage() {
    const values = new Map<string, string>();
    return {
        getItem: (key: string) => values.get(key) ?? null,
        setItem: (key: string, value: string) => values.set(key, value),
        removeItem: (key: string) => values.delete(key),
    };
}

const context = {
    entity: 'requirements' as const,
    spaceId: 'space-1',
    currentUserId: 'user-1',
    viewId: 'view-1',
};
const fields: EntityFieldDef[] = [
    { key: 'status', label: '状态', type: 'enum', operators: ['eq', 'in'], sortable: true, groupable: true },
    { key: 'title', label: '标题', type: 'text', operators: ['contains'], sortable: false },
];
const columns: EntityColumnDef<object>[] = [
    { key: 'title', label: '标题', defaultVisible: true, width: 240 },
    { key: 'status', label: '状态', defaultVisible: true, width: 120 },
];

test('builds a local preference key scoped by entity, space, user and view', () => {
    assert.equal(
        buildEntityListPreferenceStorageKey(context),
        'aicp.advanced-entity.list-preferences.v2.requirements.space-1.user-1.view-1',
    );
});

test('merges independently saved list preference sections', () => {
    const storage = createMemoryStorage();
    saveEntityListPreferences(context, {
        filter: {
            type: 'group',
            logic: 'and',
            children: [{ type: 'condition', field: 'status', op: 'eq', value: 'doing' }],
        },
        sort: [{ field: 'status', order: 'asc' }],
        groupBy: ['status'],
    }, storage);
    saveEntityListPreferences(context, {
        columns: { visible: ['title'], order: ['title', 'status'], widths: { title: 280, status: 120 } },
        pageSize: 50,
    }, storage);

    const loaded = loadEntityListPreferences(context, { fields, columns }, storage);
    assert.deepEqual(loaded, {
        filter: {
            type: 'group',
            logic: 'and',
            children: [{ type: 'condition', field: 'status', op: 'eq', value: 'doing' }],
        },
        sort: [{ field: 'status', order: 'asc' }],
        groupBy: ['status'],
        columns: {
            visible: ['title'],
            order: ['title', 'status'],
            widths: { title: 280, status: 120 },
        },
        pageSize: 50,
    });
});

test('drops incompatible API-backed settings but keeps compatible sections', () => {
    const storage = createMemoryStorage();
    saveEntityListPreferences(context, {
        filter: {
            type: 'group',
            logic: 'and',
            children: [
                { type: 'condition', field: 'removed_field', op: 'eq', value: 'old' },
                { type: 'condition', field: 'status', op: 'eq', value: 'doing' },
            ],
        },
        sort: [
            { field: 'removed_field', order: 'desc' },
            { field: 'status', order: 'asc' },
        ],
        groupBy: ['removed_field', 'status'],
        columns: {
            visible: ['removed_column', 'title'],
            order: ['removed_column', 'title'],
            widths: { removed_column: 999, title: 280 },
        },
        pageSize: 50,
    }, storage);

    assert.deepEqual(loadEntityListPreferences(context, { fields, columns }, storage), {
        filter: {
            type: 'group',
            logic: 'and',
            children: [{ type: 'condition', field: 'status', op: 'eq', value: 'doing' }],
        },
        sort: [{ field: 'status', order: 'asc' }],
        groupBy: ['status'],
        columns: {
            visible: ['title'],
            order: ['title', 'status'],
            widths: { title: 280, status: 120 },
        },
        pageSize: 50,
    });
});

test('ignores malformed, wrong-version and fully incompatible cached data', () => {
    const storage = createMemoryStorage();
    const key = buildEntityListPreferenceStorageKey(context);
    storage.setItem(key, '{broken');
    assert.equal(loadEntityListPreferences(context, { fields, columns }, storage), undefined);

    storage.setItem(key, JSON.stringify({ version: 999, preferences: { pageSize: 50 } }));
    assert.equal(loadEntityListPreferences(context, { fields, columns }, storage), undefined);

    storage.setItem(key, JSON.stringify({
        version: 2,
        preferences: {
            filter: {
                type: 'group',
                logic: 'and',
                children: [{ type: 'condition', field: 'removed', op: 'eq', value: 'old' }],
            },
            sort: [{ field: 'removed', order: 'sideways' }],
            groupBy: ['removed'],
            columns: { visible: ['removed'], order: ['removed'], widths: { removed: 100 } },
            pageSize: 1000,
        },
    }));
    assert.equal(loadEntityListPreferences(context, { fields, columns }, storage), undefined);
});

test('replaces malformed cached data when the user changes a preference again', () => {
    const storage = createMemoryStorage();
    storage.setItem(buildEntityListPreferenceStorageKey(context), '{broken');

    saveEntityListPreferences(context, { pageSize: 50 }, storage);

    assert.deepEqual(loadEntityListPreferences(context, { fields, columns }, storage), {
        pageSize: 50,
    });
});

test('applies explicit clears without mutating server defaults for omitted settings', () => {
    assert.deepEqual(applyEntityListPreferences({
        filter: { type: 'group', logic: 'and', children: [] },
        sort: [{ field: 'status', order: 'desc' }],
        groupBy: ['status'],
        pageSize: 20,
    }, {
        filter: null,
        sort: [],
        groupBy: null,
        pageSize: 50,
    }), {
        sort: [],
        pageSize: 50,
    });
});

test('normalizes cached status values and labels using schema aliases only', () => {
    const storage = createMemoryStorage();
    const statusField: EntityFieldDef = { key: 'current_visible_node', label: '需求状态', type: 'enum', operators: ['in'], valueAliases: { '需求设计': '设计中', 'UI设计': '设计中' }, normalizationVersion: 'requirement-status-v2' };
    saveEntityListPreferences(context, { filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: statusField.key, op: 'in', value: ['需求设计', 'UI设计'], dicts: { '需求设计': '需求设计', 'UI设计': 'UI设计' } }] }, pageSize: 50 }, storage);
    const result = loadEntityListPreferences(context, { fields: [statusField], columns }, storage);
    assert.deepEqual(result?.filter?.children[0], { type: 'condition', field: statusField.key, op: 'in', value: ['设计中'], dicts: { '设计中': '设计中' } });
    assert.equal(result?.pageSize, 50);
});

test('schema normalization version rewrites only this preference cache', () => {
    const storage = createMemoryStorage();
    storage.setItem('unrelated', 'keep');
    saveEntityListPreferences(context, { filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: '旧' }] }, pageSize: 50 }, storage);
    const versioned = fields.map(f => f.key === 'status' ? { ...f, normalizationVersion: 'v2', valueAliases: { '旧': '新' } } : f);
    loadEntityListPreferences(context, { fields: versioned, columns }, storage);
    const saved = JSON.parse(storage.getItem(buildEntityListPreferenceStorageKey(context))!);
    assert.equal(saved.preferences.filter.children[0].value, '新');
    assert.ok(saved.normalizationVersion.includes('v2'));
    assert.equal(saved.preferences.pageSize, 50);
    saveEntityListPreferences(context, { pageSize: 20 }, storage);
    assert.equal(JSON.parse(storage.getItem(buildEntityListPreferenceStorageKey(context))!).normalizationVersion, saved.normalizationVersion);
    assert.equal(storage.getItem('unrelated'), 'keep');
});


test('retains explicit unpin-all when saving and reloading preferences', () => {
    const storage = createMemoryStorage();
    const layout = { visible: ['title'], order: ['title'], widths: {}, fixedLeft: [] };
    saveEntityListPreferences(context, { columns: layout }, storage);
    assert.deepEqual(loadEntityListPreferences(context, { fields, columns }, storage)?.columns?.fixedLeft, []);
});

test('keeps collection operators and ID arrays in local preferences', () => {
    const storage = createMemoryStorage();
    const collectionFields: EntityFieldDef[] = [{ key: 'tags', label: '标签', type: 'enum', operators: ['containsAll', 'notContainsAll', 'setEquals'] }];
    for (const op of collectionFields[0].operators) {
        const filter = { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'tags', op, value: ['a', 'b'] }] };
        saveEntityListPreferences(context, { filter }, storage);
        assert.deepEqual(loadEntityListPreferences(context, { fields: collectionFields, columns }, storage)?.filter, filter);
    }
});


test('persists related child groups in list preferences', () => {
    const storage = createMemoryStorage();
    const childFields: EntityFieldDef[] = [{ key: 'status', label: '状态', type: 'enum', operators: ['eq'] }];
    const related: EntityFieldDef = { key: 'related_bugs', label: '关联 BUG', type: 'relation', operators: ['all'], related: { entity: 'bug', fields: childFields } };
    const filter = { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: related.key, op: 'all' as const, value: { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'status', op: 'eq' as const, value: 'open' }] } }] };
    saveEntityListPreferences(context, { filter }, storage);
    assert.deepEqual(loadEntityListPreferences(context, { fields: [related], columns }, storage)?.filter, filter);
});

const upgradedColumns: EntityColumnDef<object>[] = [
    ...columns,
    { key: 'info_review_complexity', label: '复杂度', defaultVisible: true, width: 180 },
];
const migration = { version: 'REQ-8254-complexity-v1', visible: ['info_review_complexity'] };
const compatibility = { fields, columns: upgradedColumns, columnVisibilityMigration: migration };

test('upgrades hidden default columns once without replacing other saved list preferences', () => {
    const storage = createMemoryStorage();
    const filter = { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'status', op: 'eq' as const, value: 'doing' }] };
    saveEntityListPreferences(context, {
        filter, sort: [{ field: 'status', order: 'desc' }], groupBy: ['status'], pageSize: 50,
        columns: { visible: ['title'], order: ['status', 'title', 'info_review_complexity'], widths: { title: 420, status: 130, info_review_complexity: 200 }, fixedLeft: ['title'] },
    }, storage);
    storage.setItem('unrelated', 'keep');
    const upgraded = loadEntityListPreferences(context, compatibility, storage)!;
    assert.deepEqual(upgraded.columns?.visible, ['title', 'info_review_complexity']);
    assert.deepEqual(upgraded.columns?.order, ['status', 'title', 'info_review_complexity']);
    assert.deepEqual(upgraded.columns?.widths, { title: 420, status: 130, info_review_complexity: 200 });
    assert.deepEqual(upgraded.columns?.fixedLeft, ['title']);
    assert.deepEqual(upgraded.filter, filter);
    assert.deepEqual(upgraded.sort, [{ field: 'status', order: 'desc' }]);
    assert.deepEqual(upgraded.groupBy, ['status']);
    assert.equal(upgraded.pageSize, 50);
    assert.equal(JSON.parse(storage.getItem(buildEntityListPreferenceStorageKey(context))!).columnVisibilityMigrationVersion, migration.version);

    saveEntityListPreferences(context, { columns: { ...upgraded.columns!, visible: ['title'] } }, storage);
    assert.deepEqual(loadEntityListPreferences(context, compatibility, storage)?.columns?.visible, ['title']);
    assert.equal(storage.getItem('unrelated'), 'keep');
});

test('marks a fresh list before its first user hide, without adding duplicate visible columns', () => {
    const storage = createMemoryStorage();
    const initial = loadEntityListPreferences(context, compatibility, storage)!;
    assert.deepEqual(initial.columns?.visible, ['title', 'status', 'info_review_complexity']);
    saveEntityListPreferences(context, { columns: { ...initial.columns!, visible: ['title'] } }, storage);
    assert.deepEqual(loadEntityListPreferences(context, compatibility, storage)?.columns?.visible, ['title']);

    const alreadyVisible = { ...context, viewId: 'another-system-view' };
    saveEntityListPreferences(alreadyVisible, { columns: initial.columns }, storage);
    assert.deepEqual(loadEntityListPreferences(alreadyVisible, compatibility, storage)?.columns, initial.columns);
});

test('keeps migration scoped to each list, user and space, leaving non-opted-in saved views alone', () => {
    const storage = createMemoryStorage();
    const savedColumns = { visible: ['title'], order: ['title', 'status'], widths: { title: 300 } };
    const otherScopes = [context, { ...context, currentUserId: 'user-2' }, { ...context, spaceId: 'space-2' }, { ...context, viewId: 'view-2' }];
    for (const scope of otherScopes) saveEntityListPreferences(scope, { columns: savedColumns }, storage);
    const rawOtherScopes = otherScopes.slice(1).map(scope => storage.getItem(buildEntityListPreferenceStorageKey(scope)));
    loadEntityListPreferences(context, compatibility, storage);
    assert.deepEqual(otherScopes.slice(1).map(scope => storage.getItem(buildEntityListPreferenceStorageKey(scope))), rawOtherScopes);
    for (const scope of otherScopes.slice(1)) {
        assert.deepEqual(loadEntityListPreferences(scope, { fields, columns: upgradedColumns }, storage)?.columns?.visible, ['title']);
        assert.deepEqual(loadEntityListPreferences(scope, compatibility, storage)?.columns?.visible, ['title', 'info_review_complexity']);
    }
});

test('waits for the schema column before recording a successful migration', () => {
    const storage = createMemoryStorage();
    saveEntityListPreferences(context, { pageSize: 50 }, storage);
    const key = buildEntityListPreferenceStorageKey(context);
    const before = storage.getItem(key);
    assert.deepEqual(loadEntityListPreferences(context, { fields, columns, columnVisibilityMigration: migration }, storage), { pageSize: 50 });
    assert.equal(storage.getItem(key), before);
    const upgraded = loadEntityListPreferences(context, compatibility, storage)!;
    assert.ok(upgraded.columns?.visible.includes('info_review_complexity'));
    assert.equal(upgraded.pageSize, 50);
});

test('returns upgraded columns even when browser storage rejects writes', () => {
    const storage = createMemoryStorage();
    saveEntityListPreferences(context, { columns: { visible: ['title'], order: ['title'], widths: {} } }, storage);
    const readOnly = { ...storage, setItem: () => { throw new Error('storage unavailable'); } };
    assert.deepEqual(loadEntityListPreferences(context, compatibility, readOnly)?.columns?.visible, ['title', 'info_review_complexity']);
});
