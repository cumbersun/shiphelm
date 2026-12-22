import assert from 'node:assert/strict';
import { test, vi } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import { createDefaultEntityViewConfig } from '@/components/advanced-entity/advancedEntityModel';
import { createRequirementManagementConfig, getRequirementListColumnOptions } from './requirementManagementConfig';
import type { RequirementManagementRow } from './requirementManagementTypes';

const row: RequirementManagementRow = {
    id: 'requirement-a',
    requirementNo: 'REQ-001',
    title: '需求列表视觉对齐',
    projectName: 'GateCodrive',
    status: 'in_progress',
    statusText: '验证进行中',
    priority: 'P1',
    PM: 'Sara-PMO',
    PD: 'Zoran-PD',
    DEV: '-',
    QC: '-',
    members: [
        {
            roleKey: 'PM',
            users: [
                { userId: 'pm-a', username: 'Sara-PMO', avatarUrl: 'https://example.com/sara.png' },
                { userId: 'pm-b', username: 'Sylvia-PMO' },
                { userId: 'pm-c', username: 'Francis-PMO' },
            ],
        },
    ],
    updatedAt: Date.parse('2026-07-10T02:06:40Z'),
    creatorId: 'user-a',
    participantIds: [],
    watcherIds: [],
    favoriteUserIds: [],
};

test('uses 需求状态 for the list and preserves the backend filter label', () => {
    const legacyConfig = createRequirementManagementConfig();
    assert.equal(legacyConfig.columns.find((column) => column.key === 'statusText')?.label, '需求状态');

    const schema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'enum',
            displayName: '状态字段',
            fields: [{
                key: 'current_visible_node',
                label: '需求状态',
                dataType: 'enum',
                capability: { columnable: true, filterable: true },
                columnDisplay: { jsonPath: '$.statusText' },
            }],
        }],
    };
    const schemaConfig = createRequirementManagementConfig({
        schema,
        fields: [{
            key: 'current_visible_node',
            label: '需求状态',
            type: 'enum',
            operators: ['eq', 'neq', 'in'],
        }],
        collaboratorOptions: [],
        loadFieldOptions: async () => [],
    });

    assert.equal(schemaConfig.columns.find((column) => column.key === 'current_visible_node')?.label, '需求状态');
    assert.equal(schemaConfig.fields.find((field) => field.key === 'current_visible_node')?.label, '需求状态');
});

test('adds 所属站点 as an optional column without changing the default columns', () => {
    const schema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'enum',
            displayName: '枚举',
            fields: [{
                key: 'info_review_sites',
                label: '所属站点',
                dataType: 'enum',
                capability: { columnable: true, filterable: true, sortable: true, groupable: true },
                columnDisplay: { jsonPath: '$.infoReviewSites', dictKey: 'info_review_sites' },
            }],
        }],
    };
    const config = createRequirementManagementConfig({
        schema,
        fields: [{
            key: 'info_review_sites',
            label: '所属站点',
            type: 'enum',
            operators: ['eq', 'in'],
            sortable: true,
            groupable: true,
        }],
        collaboratorOptions: [],
        loadFieldOptions: async () => [],
    });
    const column = config.columns.find((item) => item.key === 'info_review_sites');
    const viewConfig = createDefaultEntityViewConfig(config.columns);

    assert.equal(column?.label, '所属站点');
    assert.equal(column?.defaultVisible, false);
    assert.equal(viewConfig.columns?.visible.includes('info_review_sites'), false);
    assert.equal(config.fields.find((field) => field.key === 'info_review_sites')?.sortable, true);
    assert.equal(config.fields.find((field) => field.key === 'info_review_sites')?.groupable, true);
    const markup = renderToStaticMarkup(<>{column?.render?.({
        ...row,
        queryMultiValues: { info_review_sites: [{ id: 'main', label: '主站' }, { id: 'au', label: 'AU' }] },
    })}</>);
    assert.match(markup, />主站</);
    assert.match(markup, />AU</);
});

test('exposes the public requirement number as an optional resizable column from schema', () => {
    const schema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{ dataType: 'text', displayName: '文本', fields: [{
            key: 'requirement_no', label: '需求编号', dataType: 'text',
            capability: { columnable: true }, columnDisplay: { jsonPath: '$.requirementNo' },
        }] }],
    };
    const metadata = { schema, fields: [], collaboratorOptions: [], loadFieldOptions: async () => [] };
    const config = createRequirementManagementConfig(metadata);
    const column = config.columns.find(item => item.key === 'requirement_no');
    assert.ok(column);
    assert.equal(column.defaultVisible, false);
    assert.equal(column.width, 140);
    assert.ok(column.minWidth! < column.maxWidth!);
    assert.equal(getRequirementListColumnOptions(metadata).columns[0].label, '需求编号');
    assert.equal(createDefaultEntityViewConfig(config.columns).columns?.visible.includes('requirement_no'), false);
    const markup = renderToStaticMarkup(<>{column.render?.(row)}</>);
    assert.match(markup, /复制需求编号：REQ-001/);
    assert.doesNotMatch(markup, /requirement-a/);
    assert.match(renderToStaticMarkup(<>{column.render?.({ ...row, requirementNo: undefined })}</>), />-<\/span>/);
    schema.fieldGroups[0].fields![0].capability!.columnable = false;
    assert.equal(createRequirementManagementConfig(metadata).columns.length, 0);
});

test('keeps the legacy requirement columns as the default presentation', () => {
    const config = createRequirementManagementConfig();
    const viewConfig = createDefaultEntityViewConfig(config.columns);

    assert.deepEqual(viewConfig.columns?.visible, [
        'title',
        'projectName',
        'statusText',
        'priority',
        'PM',
        'PD',
        'updatedAt',
    ]);
    assert.equal(viewConfig.columns?.widths.title, 290);
    assert.equal(viewConfig.columns?.widths.statusText, 240);
    assert.equal(config.persistTemporaryFilters, true);
    assert.equal(config.columnWidthStorageVersion, 'renewal-v1');
});

test('offers creation time next to update time with consistent formatting and sorting', () => {
    const schema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'timestamptz', displayName: '时间',
            fields: ['updated', 'created'].map((name) => ({
                key: `${name}_at`, label: name === 'created' ? '创建时间' : '更新时间',
                dataType: 'timestamptz',
                capability: { columnable: true, sortable: true, filterable: true },
                columnDisplay: { jsonPath: `$.${name}At` },
            })),
        }],
    };
    const metadata = { schema, fields: [], collaboratorOptions: [], loadFieldOptions: async () => [] };
    const config = createRequirementManagementConfig(metadata);
    const options = getRequirementListColumnOptions(metadata);
    assert.deepEqual(options.columns.map((column) => column.key), ['updated_at', 'created_at']);
    assert.equal(options.defaultVisibleKeys.includes('created_at'), false);
    const column = config.columns.find((item) => item.key === 'created_at')!;
    assert.equal(column.label, '创建时间');
    assert.equal(column.sortField, 'created_at');
    assert.equal(column.defaultVisible, false);
    const createdRow = { ...row, createdAt: Date.parse('2026-07-10T02:06:40Z') };
    assert.match(renderToStaticMarkup(<>{column.render?.(createdRow)}</>), /2026-07-10 10:06:40/);
    assert.equal(renderToStaticMarkup(<>{column.render?.(createdRow)}</>),
        renderToStaticMarkup(<>{config.columns.find((item) => item.key === 'updated_at')?.render?.(row)}</>));
    for (const createdAt of [undefined, 0, NaN]) {
        assert.match(renderToStaticMarkup(<>{column.render?.({ ...row, createdAt })}</>), />-<\/span>/);
    }
    // Do not inject columns when a server explicitly withholds display capability.
    schema.fieldGroups[0].fields![1].capability!.columnable = false;
    assert.equal(createRequirementManagementConfig(metadata).columns.some((item) => item.key === 'created_at'), false);
});

test('renders the renewed single-line title and Gate UI member presentation', () => {
    const config = createRequirementManagementConfig();
    const titleColumn = config.columns.find((column) => column.key === 'title');
    const statusColumn = config.columns.find((column) => column.key === 'statusText');
    const pmColumn = config.columns.find((column) => column.key === 'PM');
    const titleMarkup = renderToStaticMarkup(<>{titleColumn?.render?.(row)}</>);
    const statusMarkup = renderToStaticMarkup(<>{statusColumn?.render?.(row)}</>);
    const pmMarkup = renderToStaticMarkup(<>{pmColumn?.render?.(row)}</>);

    assert.match(titleMarkup, /需求列表视觉对齐/);
    assert.doesNotMatch(titleMarkup, /REQ-001/);
    assert.match(statusMarkup, /验证进行中/);
    assert.doesNotMatch(pmMarkup, /ant-avatar/);
    assert.match(pmMarkup, /Sara-PMO/);
    assert.match(pmMarkup, /aria-label="查看需求详情并定位 PMO：Sara-PMO"/);
    assert.match(pmMarkup, /\+2/);
    assert.equal((pmMarkup.match(/class="requirement-people-avatar"/g) ?? []).length, 3);
    assert.match(pmMarkup, /查看全部 PMO 成员，共 3 人/);
    assert.doesNotMatch(pmMarkup, /max-width:120px/);
});

test('需求状态及生命周期状态列仅进行中显示创建天数', () => {
    const now = Date.parse('2026-11-04T12:00:00Z');
    const clock = vi.spyOn(Date, 'now').mockReturnValue(now);
    try {
        const config = createRequirementManagementConfig();
        for (const key of ['statusText', 'status']) {
            for (const status of ['in_progress', 'completed', 'terminated'] as const) {
                const markup = renderToStaticMarkup(<>{config.columns.find(column => column.key === key)?.render?.({ ...row, status, createdAt: now - 4 * 86_400_000, updatedAt: now })}</>);
                if (status === 'in_progress') assert.match(markup, /已进行 4 天/);
                else assert.doesNotMatch(markup, /已进行|历时/);
            }
        }
    } finally { clock.mockRestore(); }
});
