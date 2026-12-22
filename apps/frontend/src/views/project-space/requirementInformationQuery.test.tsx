import assert from 'node:assert/strict';
import { test } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import { createDefaultEntityViewConfig, normalizeEntityViewConfig } from '@/components/advanced-entity/advancedEntityModel';
import { createRequirementManagementConfig, getRequirementListColumnOptions } from './requirementManagementConfig';
import { applyEntityListPreferences, loadEntityListPreferences, saveEntityListPreferences } from '@/components/advanced-entity/entityListPreferenceStorage';
import { mapQuerySchemaToColumns } from '@/components/advanced-entity/queryViewPageModel';
import { loadRequirementManagementMetadata, createRequirementManagementQueryAdapter, createRequirementManagementGroupsAdapter } from './requirementManagementQueryAdapter';
import type { RequirementManagementRow } from './requirementManagementTypes';

const row: RequirementManagementRow = {
    id: 'requirement-a', title: '需求属性查询', projectName: 'Gate Codrive',
    status: 'in_progress', statusText: '需求设计', priority: 'P1',
    PM: '-', PD: '-', DEV: '-', QC: '-', updatedAt: 0, creatorId: 'user-a',
    participantIds: [], watcherIds: [], favoriteUserIds: [],
};

test('defaults complexity after priority, upgrades cached columns once and preserves later user choices', () => {
    const keys = ['title', 'priority', 'info_review_requirement_type', 'info_review_complexity', 'info_review_client_types', 'info_review_sites', 'review_result'];
    const schema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{ dataType: 'enum', displayName: '属性', fields: keys.map((key) => ({
            key, label: key, dataType: 'enum',
            capability: { columnable: true, filterable: true, sortable: true, groupable: true },
            columnDisplay: { jsonPath: '$.' + key, dictKey: key },
        })) }],
    };
    const config = createRequirementManagementConfig({
        schema,
        fields: keys.map((key) => ({ key, label: key, type: 'enum', operators: ['eq', 'in'], sortable: true, groupable: true })),
        collaboratorOptions: [], loadFieldOptions: async () => [],
    });
    const defaults = createDefaultEntityViewConfig(config.columns);
    const optionModel = getRequirementListColumnOptions({ schema, fields: config.fields, collaboratorOptions: [], loadFieldOptions: async () => [] });
    assert.deepEqual(optionModel.defaultVisibleKeys, ['title', 'priority', 'info_review_complexity']);
    assert.deepEqual(defaults.columns?.visible, ['title', 'priority', 'info_review_complexity']);
    for (const key of keys.slice(2)) {
        assert.equal(config.columns.some((column) => column.key === key), true);
        assert.equal(config.fields.find((field) => field.key === key)?.groupable, true);
    }
    const existing = normalizeEntityViewConfig({ columns: {
        visible: ['title', 'priority'], order: ['priority', 'title'], widths: { title: 420 },
    } }, config.columns);
    assert.deepEqual(existing.columns?.visible, ['title', 'priority']);
    assert.equal(existing.columns?.widths.title, 420);
    assert.deepEqual(existing.columns?.order.slice(0, 2), ['priority', 'title']);
    const cached = new Map<string, string>();
    const storage = { getItem: (key: string) => cached.get(key) ?? null, setItem: (key: string, value: string) => { cached.set(key, value); }, removeItem: (key: string) => { cached.delete(key); } };
    const context = { entity: 'requirements' as const, spaceId: 'space-a', currentUserId: 'user-a', viewId: 'all' };
    saveEntityListPreferences(context, { columns: existing.columns }, storage);
    const restored = applyEntityListPreferences(defaults, loadEntityListPreferences(context, { fields: config.fields, columns: config.columns }, storage));
    assert.deepEqual(restored.columns?.visible, ['title', 'priority']);
    assert.equal(restored.columns?.widths.title, 420);
    const migrationCompatibility = { fields: config.fields, columns: config.columns, columnVisibilityMigration: config.columnVisibilityMigration };
    const upgraded = applyEntityListPreferences(defaults, loadEntityListPreferences(context, migrationCompatibility, storage));
    assert.deepEqual(upgraded.columns?.visible, ['title', 'priority', 'info_review_complexity']);
    assert.equal(upgraded.columns?.widths.title, 420);
    assert.deepEqual(upgraded.columns?.order, restored.columns?.order);
    saveEntityListPreferences(context, { columns: { ...upgraded.columns!, visible: ['title', 'priority'] } }, storage);
    assert.deepEqual(loadEntityListPreferences(context, migrationCompatibility, storage)?.columns?.visible, ['title', 'priority']);
    const complexity = config.columns.find((column) => column.key === 'info_review_complexity');
    const markup = renderToStaticMarkup(<>{complexity?.render?.({
        ...row, queryColumnValues: { info_review_complexity: 'L3 跨端/跨系统级' },
    })}</>);
    assert.match(markup, /L3 跨端\/跨系统级/);
});


test('maps all five attributes through schema, lazy options, request payloads and row dictionaries', async () => {
    const attributes = [
        ['info_review_requirement_type', 'infoReviewRequirementType', '分类', '其它', '其它'],
        ['info_review_complexity', 'infoReviewComplexity', '复杂度', 'L3', 'L3 跨端/跨系统级'],
        ['info_review_client_types', 'infoReviewClientTypes', '所属端', 'BE', '服务端'],
        ['info_review_sites', 'infoReviewSites', '所属站点', 'MAIN', '主站'],
        ['review_result', 'reviewResult', '评审结果', 'passed', '评审通过'],
    ] as const;
    const schema: QueryPlatformSchema = { entity: 'requirement', fieldGroups: [{ dataType: 'enum', displayName: '属性', fields: attributes.map(([key, path, label]) => ({
        key, label, dataType: 'enum',
        capability: { columnable: true, filterable: true, sortable: true, groupable: true, operators: [{ operator: 'equals' }, { operator: 'in' }] },
        columnDisplay: { jsonPath: '$.' + path, dictKey: key },
        valueProvider: { endpoint: '/api/query/options?entity=requirement&fieldKey=' + key, optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' } },
    })) }] };
    const metadata = await loadRequirementManagementMetadata('space-a', {
        fetchSchema: async () => schema,
        fetchOptions: async (endpoint) => {
            const attr = attributes.find(([key]) => endpoint.endsWith(key));
            return { items: attr ? [{ value: attr[3], displayName: attr[4] }] : [] };
        },
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
    for (const [key, , , value, label] of attributes) {
        assert.equal(metadata.fields.find((field) => field.key === key)?.sortable, true);
        assert.equal(metadata.fields.find((field) => field.key === key)?.groupable, true);
        assert.deepEqual((await metadata.loadFieldOptions(key)).map(({ value, label }) => ({ value, label })), [{ value, label }]);
    }
    const config = createRequirementManagementConfig(metadata);
    const query = createRequirementManagementQueryAdapter(metadata.fields, { search: async (payload) => {
        assert.equal(payload.filter?.field, 'info_review_complexity');
        assert.equal(payload.filter?.operator, 'equals');
        assert.deepEqual(payload.sort, [{ key: 'info_review_complexity', direction: 'asc' }]);
        return {
            entity: 'requirement', pagination: { total: 1, page: 1, pageSize: 20, hasMore: false },
            items: [{ id: row.id, title: row.title, infoReviewRequirementType: '其它', infoReviewComplexity: 'L3', infoReviewClientTypes: ['BE'], infoReviewSites: ['MAIN'], reviewResult: 'passed' }],
            dicts: Object.fromEntries(attributes.map(([key, , , value, label]) => [key, { [value]: label }])),
        };
    } }, mapQuerySchemaToColumns(schema));
    const result = await query({ page: 1, pageSize: 20, config: {
        filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'info_review_complexity', op: 'eq', value: 'L3' }] },
        sort: [{ field: 'info_review_complexity', order: 'asc' }],
    } });
    for (const [key, , , , label] of attributes) {
        assert.equal(result.list[0].queryColumnValues?.[key], label);
        const column = config.columns.find((column) => column.key === key);
        const html = renderToStaticMarkup(<>{column?.render?.(result.list[0])}</>);
        assert.ok(html.includes(label), key + ' must render its dictionary label');
    }
    const groups = createRequirementManagementGroupsAdapter(metadata.fields, { groups: async (payload) => {
        assert.deepEqual(payload.groupBy, [{ key: 'info_review_client_types' }, { key: 'review_result' }]);
        return { entity: 'requirement', groups: [], dicts: {} };
    } });
    await groups({ config: { groupBy: ['info_review_client_types', 'review_result'] } });
});
