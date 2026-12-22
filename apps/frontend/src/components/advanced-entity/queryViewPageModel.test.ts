import assert from 'node:assert/strict';
import test from 'node:test';
import type { QueryPlatformSchema } from '@/api/queryPlatformApi';
import type { EntityFieldDef, EntityView } from './advancedEntityTypes';
import {
    buildCapabilityDrivenSystemViews,
    buildNewQueryViewConfig,
    buildQueryViewDetailConfig,
    formatRequirementScheduleRange,
    formatQueryViewTimeValue,
    mapQueryViewColumnValues,
    mapQuerySchemaToColumns,
    normalizeRequirementNodeSchedules,
    queryViewColumnMatches,
    readMappedQueryViewColumn,
    readRequirementNodeSchedules,
    readQueryViewCell,
    readSafeJsonPath,
    resolveQueryViewColumns,
    toPersistedEntityViewConfig,
} from './queryViewPageModel.js';

test('formats requirement site codes with the column dictionary', () => {
    assert.equal(readQueryViewCell(
        { infoReviewSites: ['AU', 'MAIN', 'NONE'] },
        { key: 'info_review_sites', label: '所属站点', jsonPath: '$.infoReviewSites', dictKey: 'info_review_sites' },
        { info_review_sites: { MAIN: '主站', AU: 'AU', NONE: '不涉及' } },
    ), 'AU、主站、不涉及');
    assert.equal(readQueryViewCell(
        { infoReviewSites: [] },
        { key: 'info_review_sites', label: '所属站点', jsonPath: '$.infoReviewSites', dictKey: 'info_review_sites' },
        { info_review_sites: { MAIN: '主站' } },
    ), '-');
});

const allView: EntityView = {
    id: 'requirements_system_all',
    entity: 'requirements',
    name: '全部',
    visibility: 'space',
    isSystem: true,
    config: { baseView: 'all' },
};

const mineFields: EntityFieldDef[] = [
    { key: 'mine_created', label: '我创建的', type: 'mine', operators: ['eq'] },
    { key: 'mine_participated', label: '我参与的', type: 'mine', operators: ['eq'] },
    { key: 'mine_watching', label: '我关注的', type: 'mine', operators: ['eq'] },
];

function createSchema(): QueryPlatformSchema {
    return {
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'mine',
            displayName: '与我相关',
            fields: mineFields.map((field) => ({
                key: field.key,
                label: field.label,
                dataType: 'mine',
                capability: {
                    filterable: true,
                    operators: [{ operator: 'equals' }],
                },
            })),
        }],
    };
}

test('builds only Schema-backed fixed views and disables every write action', () => {
    const schema = createSchema();
    schema.fieldGroups[0].fields = schema.fieldGroups[0].fields.filter((field) => field.key !== 'mine_watching');

    const views = buildCapabilityDrivenSystemViews([allView], mineFields, schema);

    assert.deepEqual(views.map((view) => view.config.baseView), [
        'all',
        'mine_created',
        'mine_participated',
    ]);
    assert.equal(views.every((view) => view.enableWrite === false), true);
    assert.equal(views.every((view) => view.editable === false), true);
    assert.equal(views.every((view) => view.deletable === false), true);
});

test('requires explicit filterable and equals capabilities for a fixed view', () => {
    const schema = createSchema();
    const created = schema.fieldGroups[0].fields.find((field) => field.key === 'mine_created');
    if (created?.capability) created.capability.filterable = false;
    const participated = schema.fieldGroups[0].fields.find((field) => field.key === 'mine_participated');
    if (participated?.capability) participated.capability.operators = [{ operator: 'in' }];

    const views = buildCapabilityDrivenSystemViews([allView], mineFields, schema);

    assert.deepEqual(views.map((view) => view.config.baseView), ['all', 'mine_watching']);
});

test('maps display-only Schema fields independently from filter capabilities', () => {
    const schema: QueryPlatformSchema = {
        entity: 'project',
        fieldGroups: [{
            dataType: 'text',
            displayName: '基础字段',
            fields: [
                {
                    key: 'name',
                    label: '项目名称',
                    dataType: 'text',
                    capability: { filterable: false, columnable: true },
                    columnDisplay: { jsonPath: '$.project.name' },
                },
                {
                    key: 'hidden',
                    label: '隐藏字段',
                    dataType: 'text',
                    capability: { filterable: true, columnable: false },
                    columnDisplay: { jsonPath: '$.hidden' },
                },
            ],
        }],
    };

    assert.deepEqual(mapQuerySchemaToColumns(schema), [{
        key: 'name',
        label: '项目名称',
        jsonPath: '$.project.name',
        dictKey: undefined,
        editable: undefined,
    }]);
});

test('requires columnable for requirement schedule and applies its frontend jsonPath fallback', () => {
    const schema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'text',
            displayName: '基础字段',
            fields: [{
                key: 'title',
                label: '需求名称',
                dataType: 'text',
                capability: { columnable: true },
                columnDisplay: { jsonPath: '$.title' },
            }],
        }],
    };

    assert.deepEqual(mapQuerySchemaToColumns(schema).map((column) => column.key), ['title']);

    schema.fieldGroups[0].fields.push({
        key: 'node_schedules',
        label: '需求排期',
        dataType: 'object',
        capability: { columnable: true },
    });
    assert.deepEqual(mapQuerySchemaToColumns(schema).map((column) => column.key), ['title', 'node_schedules']);
    assert.equal(mapQuerySchemaToColumns(schema)[1].jsonPath, '$.nodeSchedules');

    schema.fieldGroups[0].fields[1] = {
        key: 'schedule_payload',
        label: '排期数据',
        dataType: 'object',
        capability: { columnable: true },
        columnDisplay: { jsonPath: '$.nodeSchedules' },
    };
    assert.deepEqual(mapQuerySchemaToColumns(schema).map((column) => column.key), ['title', 'schedule_payload']);
});

test('builds a new view with all schema columns and the standard page size', () => {
    const schema: QueryPlatformSchema = {
        entity: 'bug',
        fieldGroups: [{
            dataType: 'text',
            displayName: '基础字段',
            fields: [
                {
                    key: 'title',
                    label: 'Bug 名称',
                    dataType: 'text',
                    capability: { columnable: true },
                    columnDisplay: { jsonPath: '$.title' },
                },
                {
                    key: 'internal',
                    label: '内部字段',
                    dataType: 'text',
                    capability: { columnable: false },
                    columnDisplay: { jsonPath: '$.internal' },
                },
            ],
        }],
    };

    assert.deepEqual(buildNewQueryViewConfig(schema), {
        columns: {
            visible: ['title'],
            order: ['title'],
            widths: {},
        },
        pageSize: 20,
    });
});

test('hides identifiers by default but preserves explicit column selections', () => {
    for (const key of ['requirement_no', 'projectNo', 'bug_no', 'mission_no', 'feedback_no']) {
        const columns = [
            { key: 'title', label: '名称', jsonPath: '$.title' },
            { key, label: '业务编号', jsonPath: `$.${key}` },
        ];
        assert.deepEqual(resolveQueryViewColumns(undefined, columns, undefined).persistedKeys, ['title']);
        assert.deepEqual(resolveQueryViewColumns(undefined, columns, ['title']).persistedKeys, ['title']);
        assert.deepEqual(resolveQueryViewColumns(undefined, columns, ['title', key]).persistedKeys, ['title', key]);
        assert.equal(resolveQueryViewColumns(undefined, columns, undefined).columns.length, 2);
    }
});

test('a new view keeps the identifier available but initially unchecked', () => {
    const config = buildNewQueryViewConfig({
        entity: 'requirement',
        fieldGroups: [{ dataType: 'text', displayName: '文本', fields: [
            { key: 'title', label: '需求名称', dataType: 'text', capability: { columnable: true }, columnDisplay: { jsonPath: '$.title' } },
            { key: 'requirement_no', label: '需求编号', dataType: 'text', capability: { columnable: true }, columnDisplay: { jsonPath: '$.requirementNo' } },
        ] }],
    });
    assert.deepEqual(config.columns?.visible, ['title']);
    assert.deepEqual(config.columns?.order, ['title', 'requirement_no']);
});

test('resolves requirement-list column keys against Schema columns in API order', () => {
    const result = resolveQueryViewColumns('requirements', [
        { key: 'title', label: '需求名称', jsonPath: '$.title' },
        { key: 'project', label: '所属项目', jsonPath: '$.projectName' },
        { key: 'status', label: '需求状态', jsonPath: '$.status' },
        { key: 'priority', label: '优先级', jsonPath: '$.priority' },
        { key: 'pd', label: 'PD', jsonPath: '$.members' },
        { key: 'pmo', label: 'PMO', jsonPath: '$.members' },
        { key: 'updated_at', label: '更新时间', jsonPath: '$.updatedAt' },
    ], ['title', 'projectName', 'status', 'priority', 'PM', 'PD', 'updatedAt']);

    assert.deepEqual(result.persistedKeys, [
        'title',
        'project',
        'status',
        'priority',
        'pmo',
        'pd',
        'updated_at',
    ]);
    assert.deepEqual(result.columns.find((column) => column.key === 'updated_at'), {
        key: 'updated_at',
        label: '更新时间',
        jsonPath: '$.updatedAt',
    });
});

test('matches persisted columns by normalized key and jsonPath leaf', () => {
    const result = resolveQueryViewColumns('projects', [
        { key: 'updated_at', label: '更新时间', jsonPath: '$.updatedAt' },
        { key: 'project', label: '所属项目', jsonPath: '$.projectName' },
    ], ['updatedAt', 'projectName']);

    assert.deepEqual(result.persistedKeys, ['updated_at', 'project']);
});

test('renders dictionaries, missing dictionaries, empty values and arrays safely', () => {
    const statusColumn = { key: 'status', label: '状态', jsonPath: '$.status', dictKey: 'status' };
    const tagsColumn = { key: 'tags', label: '标签', jsonPath: '$.detail.tags', dictKey: 'tags' };
    const clientTypeColumn = {
        key: 'client_type',
        label: '缺陷所属端',
        jsonPath: '$.clientType[*]',
        dictKey: 'client_type',
    };
    const assigneeColumn = {
        key: 'assignee_user',
        label: 'bug经办人',
        jsonPath: '$.assigneeUserIds[*]',
        dictKey: 'assignee_user',
    };

    assert.equal(readQueryViewCell({ status: 1 }, statusColumn, { status: { '1': '进行中' } }), '进行中');
    assert.equal(readQueryViewCell({ status: 2 }, statusColumn, {}), '2');
    assert.equal(readQueryViewCell({ status: null }, statusColumn, { status: {} }), '-');
    assert.equal(readQueryViewCell({ detail: { tags: ['a', 'b'] } }, tagsColumn, {
        tags: { a: '前端', b: '后端' },
    }), '前端、后端');
    assert.equal(readQueryViewCell({ clientType: ['web', 'ios'] }, clientTypeColumn, {
        client_type: { web: 'Web端', ios: 'iOS端' },
    }), 'Web端、iOS端');
    assert.equal(readQueryViewCell({ assigneeUserIds: ['user-a', 'user-b'] }, assigneeColumn, {
        assignee_user: { 'user-a': '张三', 'user-b': '李四' },
    }), '张三、李四');
    assert.equal(readSafeJsonPath({ detail: { title: '需求' } }, '$.detail.title'), '需求');
    assert.deepEqual(
        readSafeJsonPath({ items: [{ name: '前端' }, { name: '后端' }] }, '$.items[*].name'),
        ['前端', '后端'],
    );
    assert.equal(readSafeJsonPath({ detail: {} }, 'detail.title'), undefined);
});

test('maps schema column values for business lists with jsonPath and dictionaries', () => {
    const columns = [
        { key: 'title', label: '标题', jsonPath: '$.detail.title' },
        { key: 'status', label: '状态', jsonPath: '$.status', dictKey: 'status' },
        { key: 'proposed_at', label: '立项时间', jsonPath: '$.proposedAt' },
        { key: 'updated_at', label: '更新时间', jsonPath: '$.updatedAt' },
    ];
    const values = mapQueryViewColumnValues({
        detail: { title: '登录异常' },
        status: 1,
        proposedAt: 1_780_488_000,
        updatedAt: '2026-06-03 14:30:00',
    }, columns, {
        status: { '1': '处理中' },
    });

    assert.deepEqual(values, {
        title: '登录异常',
        status: '处理中',
        proposed_at: '2026-06-03',
        updated_at: '2026-06-03 14:30',
    });
    assert.equal(readMappedQueryViewColumn({ queryColumnValues: values }, 'status'), '处理中');
    assert.equal(readMappedQueryViewColumn({}, 'status'), '-');
    assert.equal(queryViewColumnMatches(columns[0], ['title']), true);
    assert.equal(queryViewColumnMatches(columns[0], ['status']), false);
});

test('keeps project business-line columns isolated to their schema json paths', () => {
    const columns = [
        { key: 'initiator_business', label: '发起业务线', jsonPath: '$.businessId', dictKey: 'initiator_business' },
        { key: 'lead_business', label: '主导业务线', jsonPath: '$.leadBusinessId', dictKey: 'lead_business' },
        { key: 'collaborator_business', label: '协作业务线', jsonPath: '$.businessIds[*]', dictKey: 'collaborator_business' },
    ];
    const values = mapQueryViewColumnValues({
        businessId: 'initiator-1',
        leadBusinessId: 'lead-1',
        businessIds: ['collaborator-1'],
    }, columns, {
        initiator_business: { 'initiator-1': '发起线' },
        lead_business: { 'lead-1': '主导线' },
        collaborator_business: { 'collaborator-1': '协作线' },
    });

    assert.deepEqual(values, {
        initiator_business: '发起线',
        lead_business: '主导线',
        collaborator_business: '协作线',
    });
    assert.deepEqual(
        mapQueryViewColumnValues({ businessId: 'initiator-1' }, columns, {
            initiator_business: { 'initiator-1': '发起线' },
        }),
        {
            initiator_business: '发起线',
            lead_business: '-',
            collaborator_business: '-',
        },
    );
});

test('formats query view timestamps while preserving date and date-time semantics', () => {
    const seconds = 1_780_488_000;
    const milliseconds = seconds * 1000;

    assert.equal(formatQueryViewTimeValue(seconds), '2026-06-03');
    assert.equal(formatQueryViewTimeValue(String(seconds)), '2026-06-03');
    assert.equal(formatQueryViewTimeValue(milliseconds), '2026-06-03');
    assert.equal(formatQueryViewTimeValue('2026-06-03 14:30:00', true), '2026-06-03 14:30');
    assert.equal(formatQueryViewTimeValue(null), undefined);
    assert.equal(formatQueryViewTimeValue('invalid-time'), undefined);
});

test('normalizes requirement node schedules for the nested schedule column', () => {
    const schedules = normalizeRequirementNodeSchedules([
        {
            nodeTitle: 'UI设计',
            requirementNodeId: 'node-empty',
            users: [],
        },
        {
            nodeTitle: '需求开发',
            requirementNodeId: 'node-dev',
            plannedStartAt: '2026-07-21T00:00:00Z',
            plannedEndAt: '2026-07-26T00:00:00Z',
            users: [
                {
                    id: 'user-a',
                    username: 'Totoro',
                    avatarUrl: '[avatar](https://example.com/totoro.png)',
                },
                {
                    id: 'user-b',
                    userKey: 'rica-qc',
                },
            ],
        },
        {
            nodeTitle: '需求验收',
            requirementNodeId: 'node-acceptance',
            users: [{ id: 'user-c', username: 'Mikin' }],
        },
    ]);

    assert.equal(schedules.length, 1);
    assert.deepEqual(schedules[0].users, [
        { id: 'user-a', name: 'Totoro', avatarUrl: 'https://example.com/totoro.png' },
        { id: 'user-b', name: 'rica-qc', avatarUrl: undefined },
    ]);
    assert.equal(formatRequirementScheduleRange(schedules[0]), '2026/07/21 - 2026/07/26');
});

test('reads requirement schedules with frontend rules when schema only provides the row path', () => {
    const schedules = readRequirementNodeSchedules({
        nodeSchedules: [{
            nodeTitle: '需求开发',
            requirementNodeId: 'node-dev',
            plannedStartAt: '2026-07-21T00:00:00Z',
            plannedEndAt: '2026-07-26T00:00:00Z',
            users: [{ id: 'user-a', username: 'Totoro' }],
        }],
    }, {
        key: 'schedule_payload',
        label: '排期数据',
        jsonPath: '$.nodeSchedules',
    });

    assert.deepEqual(schedules, [{
        nodeTitle: '需求开发',
        requirementNodeId: 'node-dev',
        plannedStartAt: '2026-07-21T00:00:00Z',
        plannedEndAt: '2026-07-26T00:00:00Z',
        users: [{ id: 'user-a', name: 'Totoro', avatarUrl: undefined }],
    }]);
    assert.deepEqual(readRequirementNodeSchedules({}, {
        key: 'other',
        label: '其他字段',
        jsonPath: '$.other',
    }), []);
});

test('persists visible column order and pageSize but excludes local widths', () => {
    assert.deepEqual(toPersistedEntityViewConfig({
        filter: { type: 'group', logic: 'and', children: [] },
        sort: [{ field: 'updated_at', order: 'desc' }],
        groupBy: ['status'],
        columns: {
            visible: ['status', 'title'],
            order: ['title', 'priority', 'status'],
            widths: { title: 320 },
        },
        pageSize: 50,
    }), {
        filter: { type: 'group', logic: 'and', children: [] },
        sort: [{ field: 'updated_at', order: 'desc' }],
        groupBy: ['status'],
        columns: ['title', 'status'],
        pageSize: 50,
    });
});

test('preserves saved composite grouping while hydrating local detail columns', () => {
    assert.deepEqual(buildQueryViewDetailConfig({
        filter: { type: 'group', logic: 'and', children: [] },
        sort: [{ field: 'updated_at', order: 'desc' }],
        groupBy: ['status', 'priority'],
        pageSize: 50,
    }, {
        visible: ['title', 'status'],
        order: ['title', 'status'],
        widths: { title: 320 },
    }), {
        filter: { type: 'group', logic: 'and', children: [] },
        sort: [{ field: 'updated_at', order: 'desc' }],
        groupBy: ['status', 'priority'],
        columns: {
            visible: ['title', 'status'],
            order: ['title', 'status'],
            widths: { title: 320 },
        },
        pageSize: 50,
    });
});

test('saved detail hydration retains explicit pins and unpin-all, and dirty comparison includes pins', () => {
    const columns = { visible: ['title', 'status'], order: ['title', 'status'], widths: {} };
    for (const fixedLeft of [[], ['status'], ['title', 'status']]) {
        const hydrated = buildQueryViewDetailConfig({ columns: { ...columns, fixedLeft } }, columns);
        assert.deepEqual(hydrated.columns?.fixedLeft, fixedLeft);
        assert.deepEqual(toPersistedEntityViewConfig(hydrated).fixedLeft, fixedLeft);
    }
    assert.deepEqual(buildQueryViewDetailConfig({ columns: { ...columns, fixedLeft: ['removed', 'status'] } }, columns).columns?.fixedLeft, ['status']);
    assert.equal(buildQueryViewDetailConfig({}, columns).columns?.fixedLeft, undefined);
});

for (const [entity, expected, optional] of [
    ['project', ['title', 'project_type', 'health_status', 'project_level', 'status', 'lead_business', 'pmo', 'requirement_count', 'approval_date'], ['pdo', 'benefit_achievement']],
    ['requirement', ['title', 'current_visible_node', 'workflow_template', 'priority', 'info_review_complexity', 'project', 'pd', 'pmo', 'updated_at'], ['requirement_no', 'created_at', 'dev']],
    ['bug', ['bug_no', 'title', 'requirement_no', 'status', 'severity', 'client_type', 'assignee', 'updated_at'], ['note', 'created_at']],
] as const) {
    test(`new ${entity} view uses list defaults and leaves optional columns available`, () => {
        const config = buildNewQueryViewConfig({ entity, fieldGroups: [{ dataType: 'text', displayName: '字段', fields: [...optional, ...expected].map(key => ({ key, dataType: 'text', capability: { columnable: true }, columnDisplay: { jsonPath: `$.${key}` } })) }] });
        assert.deepEqual(config.columns?.visible, [...expected]);
        assert.deepEqual(config.columns?.order, [...expected, ...optional]);
    });
}
