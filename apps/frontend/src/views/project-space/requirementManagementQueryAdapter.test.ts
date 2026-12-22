import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import assert from 'node:assert/strict';
// The adapter imports browser API modules and requires Vite's import.meta.env.
import { test, vi } from 'vitest';
import * as queryPlatformApi from '@/api/queryPlatformApi';
import { queryEntityRows, queryEntityGroups } from './legacyEntityQueryAdapter';
import type {
    QueryPlatformFilterNode,
    QueryPlatformSchema,
    QueryPlatformSearchRequest,
    QueryViewDto,
    QueryViewWritePayload,
} from '@/api/queryPlatformApi.js';
import type { UsersListQuery } from '@/api/requirementApi.js';
import { applyEntityViewConfigPatch } from '@/components/advanced-entity/advancedEntityModel.js';
import { resolveEntityGroupTree } from '@/components/advanced-entity/entityGroupModel';
import {
    buildCreateViewPayload,
    buildSaveAsViewCollaboratorPayload,
    buildPatchViewPayload,
    buildRequirementSearchRequest,
    buildQueryEntitySearchRequest,
    buildQueryEntityGroupsRequest,
    createAllQueryEntityViewStore,
    createQueryEntityViewStore,
    createRequirementManagementQueryAdapter,
    loadQueryEntityMetadata,
    mapQuerySchemaToFields,
    mapQueryViewDto,
    resolveQueryUsers,
    searchQueryUsers,
    searchQueryViewCollaborators,
} from './requirementManagementQueryAdapter.js';

const schema: QueryPlatformSchema = {
    entity: 'requirement',
    fieldGroups: [
        {
            dataType: 'text',
            displayName: '文本',
            fields: [
                {
                    key: 'title',
                    label: '需求名称',
                    dataType: 'text',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        sortable: true,
                        operators: [
                            { operator: 'contains', displayName: '包含' },
                            { operator: 'equals', displayName: '等于' },
                        ],
                    },
                },
            ],
        },
        {
            dataType: 'enum',
            displayName: '枚举',
            fields: [
                {
                    key: 'status',
                    label: '状态',
                    dataType: 'enum',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        sortable: true,
                        groupable: true,
                        operators: [
                            { operator: 'equals', displayName: '等于' },
                            { operator: 'not_equals', displayName: '不等于' },
                            { operator: 'in', displayName: '存在选项属于' },
                        ],
                    },
                },
            ],
        },
        {
            dataType: 'user',
            displayName: '人员',
            fields: [
                {
                    key: 'user',
                    label: '参与人',
                    dataType: 'user',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        operators: [
                            { operator: 'equals', displayName: '等于' },
                            { operator: 'in', displayName: '存在选项属于' },
                            { operator: 'all_not_in', displayName: '全部选项均不属于' },
                        ],
                    },
                },
            ],
        },
        {
            dataType: 'mine',
            displayName: '与我相关',
            fields: [
                {
                    key: 'mine_participated',
                    label: '我参与的',
                    dataType: 'mine',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        operators: [{ operator: 'equals', displayName: '等于' }],
                    },
                },
                {
                    key: 'mine_created',
                    label: '我创建的',
                    dataType: 'mine',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        operators: [{ operator: 'equals', displayName: '等于' }],
                    },
                },
            ],
        },
        {
            dataType: 'date',
            displayName: '日期',
            fields: [
                {
                    key: 'created_at',
                    label: '创建时间',
                    dataType: 'date',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        sortable: true,
                        groupable: true,
                        operators: [
                            { operator: 'between', displayName: '介于' },
                            { operator: 'gte', displayName: '大于等于' },
                        ],
                    },
                },
                {
                    key: 'updated_at',
                    label: '更新时间',
                    dataType: 'timestamptz',
                    capability: {
                        filterable: true, filterUIVisible: true,
                        sortable: true,
                        operators: [
                            { operator: 'between', displayName: '介于' },
                            { operator: 'gte', displayName: '大于等于' },
                        ],
                    },
                },
            ],
        },
    ],
};

test('computed comparison fields use numeric controls while identifiers and dates retain their types', () => {
    const numericSchema: QueryPlatformSchema = { entity: 'project', fieldGroups: [{ dataType: 'other', displayName: '其他', fields: [
        { key: 'project_cycle_days', label: '项目周期（天）', dataType: 'other', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }, { operator: 'between' }] } },
        { key: 'id', label: 'ID', dataType: 'other', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'in' }] } },
        { key: 'created_at', label: '创建时间', dataType: 'timestamptz', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'between' }] } },
    ] }] };
    assert.deepEqual(mapQuerySchemaToFields(numericSchema, new Map()).map((field) => [field.key, field.type]), [
        ['project_cycle_days', 'number'], ['id', 'other'], ['created_at', 'date'],
    ]);
    assert.equal(mapQuerySchemaToFields(numericSchema).find((field) => field.key === 'created_at')?.dateType, 'timestamptz');
});

const fields = mapQuerySchemaToFields(schema, new Map([
    ['status', [
        { value: 'pending', label: '待处理' },
        { value: 'in_progress', label: '进行中' },
        { value: 'completed', label: '已完成' },
    ]],
    ['user', [{ value: 'user-a', label: 'Alice' }]],
]));

test('exposes 所属站点 for filter, sort, and group', () => {
    const mapped = mapQuerySchemaToFields({
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'enum',
            displayName: '枚举',
            fields: [{
                key: 'info_review_sites',
                label: '所属站点',
                dataType: 'enum',
                capability: {
                    filterable: true, filterUIVisible: true,
                    sortable: true,
                    groupable: true,
                    columnable: true,
                    operators: [
                        { operator: 'equals', displayName: '等于' },
                        { operator: 'in', displayName: '存在选项属于' },
                        { operator: 'is_empty', displayName: '为空' },
                    ],
                },
                valueProvider: {
                    endpoint: '/api/query/options?entity=requirement&fieldKey=info_review_sites',
                    optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' },
                },
            }],
        }],
    }, new Map([['info_review_sites', [{ value: 'MAIN', label: '主站' }]]]));
    const field = mapped.find((item) => item.key === 'info_review_sites');
    assert.equal(field?.label, '所属站点');
    assert.equal(field?.sortable, true);
    assert.equal(field?.groupable, true);
    assert.equal(field?.optionsLoadable, true);
    assert.equal(field?.options?.[0]?.label, '主站');
    assert.deepEqual(field?.operators, ['eq', 'in', 'empty']);
});

test('keeps a filter field only when filterable and filterUIVisible are both true', () => {
    const mapped = mapQuerySchemaToFields({
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'text',
            displayName: '文本',
            fields: [
                {
                    key: 'title',
                    label: '需求名称',
                    dataType: 'text',
                    capability: {
                        filterable: true,
                        filterUIVisible: true,
                        operators: [{ operator: 'contains', displayName: '包含' }],
                    },
                },
                {
                    key: 'id',
                    label: '需求UUID',
                    dataType: 'text',
                    capability: {
                        filterable: true,
                        filterUIVisible: false,
                        operators: [{ operator: 'equals', displayName: '等于' }],
                    },
                },
                {
                    key: 'actual_proposer',
                    label: '实际提出人',
                    dataType: 'user',
                    capability: {
                        filterable: false,
                        filterUIVisible: true,
                        operators: [{ operator: 'equals', displayName: '等于' }],
                    },
                },
            ],
        }],
    });

    assert.deepEqual(mapped.map((field) => field.key), ['title']);
});

test('maps backend Schema capabilities and operator metadata into frontend fields', () => {
    assert.deepEqual(fields.map((field) => field.key), [
        'title',
        'status',
        'user',
        'mine_participated',
        'mine_created',
        'created_at',
        'updated_at',
    ]);
    assert.deepEqual(fields.find((field) => field.key === 'user')?.operators, ['eq', 'in', 'notIn']);
    assert.equal(fields.find((field) => field.key === 'mine_participated')?.type, 'mine');
    assert.equal(fields.find((field) => field.key === 'status')?.groupable, true);
    assert.equal(fields.find((field) => field.key === 'status')?.options?.[0]?.label, '待处理');
    assert.equal(fields.find((field) => field.key === 'updated_at')?.type, 'date');
});

test('searches active view collaborators remotely with the trimmed keyword', async () => {
    const calls: unknown[] = [];
    const options = await searchQueryViewCollaborators('  sally  ', {
        fetchUsers: async (query) => {
            calls.push(query);
            return {
                list: [{
                    id: 'user-a',
                    userKey: 'sally-a',
                    username: 'Sally',
                    avatarUrl: 'https://example.com/sally.png',
                    status: 'ACTIVE',
                    roles: [],
                    createdAt: 0,
                    updatedAt: 0,
                }],
                total: 1,
            };
        },
    });

    assert.deepEqual(calls, [{
        status: 'ACTIVE',
        keyword: 'sally',
        page: 1,
        pageSize: 50,
    }]);
    assert.deepEqual(options, [{ value: 'user-a', label: 'Sally', avatarUrl: 'https://example.com/sally.png' }]);
});

test('loads the shared collaborator directory when the save-view modal opens', async () => {
    const calls: Array<UsersListQuery | undefined> = [];
    const options = await searchQueryViewCollaborators('', {
        fetchUsers: async (query) => {
            calls.push(query);
            return {
                list: [{
                    id: 'user-a',
                    userKey: 'alice',
                    username: 'Alice',
                    avatarUrl: 'https://example.com/alice.png',
                    status: 'ACTIVE',
                    roles: [],
                    createdAt: 0,
                    updatedAt: 0,
                }],
                total: 1,
            };
        },
    });

    assert.deepEqual(calls, [undefined]);
    assert.deepEqual(options, [{ value: 'user-a', label: 'Alice', avatarUrl: 'https://example.com/alice.png' }]);
});

test('skips the remote user request when the filter keyword is blank', async () => {
    let called = false;
    const options = await searchQueryUsers('   ', {
        fetchUsers: async () => {
            called = true;
            return { list: [], total: 0 };
        },
    });

    assert.equal(called, false);
    assert.deepEqual(options, []);
});

test('resolves saved filter user IDs from the shared user directory', async () => {
    let requestCount = 0;
    let receivedQuery: unknown = 'not-called';
    const fetchUsers = async (query?: UsersListQuery) => {
        requestCount += 1;
        receivedQuery = query;
        return {
            list: [
                {
                    id: 'user-a',
                    userKey: 'alice',
                    username: 'Alice',
                    status: 'ACTIVE',
                    roles: [],
                    createdAt: 0,
                    updatedAt: 0,
                },
                {
                    id: 'user-b',
                    userKey: 'bob',
                    username: 'Bob',
                    status: 'ACTIVE',
                    roles: [],
                    createdAt: 0,
                    updatedAt: 0,
                },
            ],
            total: 2,
        };
    };
    const options = await resolveQueryUsers(['user-b', 'missing-user'], {
        fetchUsers,
    });
    const cachedOptions = await resolveQueryUsers(['user-a'], { fetchUsers });

    assert.equal(receivedQuery, undefined);
    assert.equal(requestCount, 1);
    assert.deepEqual(options, [{ value: 'user-b', label: 'Bob' }]);
    assert.deepEqual(cachedOptions, [{ value: 'user-a', label: 'Alice' }]);
});

test('defers the user directory request until the user filter is selected and reuses its cache', async () => {
    let requestCount = 0;
    let receivedQuery: UsersListQuery | undefined = { page: 99 };
    const fetchUsers = async (query?: UsersListQuery) => {
        requestCount += 1;
        receivedQuery = query;
        return {
            list: [{
                id: 'user-a',
                userKey: 'alice',
                username: 'Alice',
                status: 'ACTIVE',
                roles: [],
                createdAt: 0,
                updatedAt: 0,
            }],
            total: 1,
        };
    };

    const metadata = await loadQueryEntityMetadata('requirement', undefined, {
        fetchSchema: async () => schema,
        fetchOptions: async () => [],
        fetchUsers,
    });
    assert.equal(requestCount, 0);
    assert.equal(metadata.fields.find((field) => field.key === 'user')?.options, undefined);

    const userOptions = await metadata.loadFieldOptions('user');
    const cachedUserOptions = await metadata.loadFieldOptions('user');
    const resolvedOptions = await resolveQueryUsers(['user-a'], { fetchUsers });

    assert.equal(receivedQuery, undefined);
    assert.equal(requestCount, 1);
    assert.deepEqual(userOptions, [
        { value: 'user-a', label: 'Alice' },
    ]);
    assert.deepEqual(cachedUserOptions, userOptions);
    assert.deepEqual(resolvedOptions, [{ value: 'user-a', label: 'Alice' }]);
});

test('builds hierarchical field options from recursive option mappings', async () => {
    const hierarchicalSchema: QueryPlatformSchema = {
        entity: 'project',
        fieldGroups: [{
            dataType: 'enum',
            displayName: '选择',
            fields: [{
                key: 'lead_business',
                label: '主导业务线',
                dataType: 'enum',
                capability: {
                    filterable: true, filterUIVisible: true,
                    operators: [
                        { operator: 'equals', displayName: '等于' },
                        { operator: 'in', displayName: '属于' },
                    ],
                },
                valueProvider: {
                    endpoint: '/api/businesses?spaceId={spaceId}',
                    optionMapping: {
                        listPath: '$.data.list[*]',
                        valuePath: 'id',
                        displayNamePath: 'name',
                        hasChild: true,
                        children: {
                            listPath: 'children[*]',
                            valuePath: 'id',
                            displayNamePath: 'name',
                            hasChild: false,
                        },
                    },
                },
            }],
        }],
    };
    const requestedEndpoints: string[] = [];
    const metadata = await loadQueryEntityMetadata('project', 'space-a', {
        fetchSchema: async () => hierarchicalSchema,
        fetchOptions: async (endpoint) => {
            requestedEndpoints.push(endpoint);
            return {
                data: {
                    list: [{
                        id: 'business-a',
                        name: '业务线 A',
                        children: [
                            { id: 'business-a-1', name: '业务线 A-1' },
                            { id: 'business-a-2', name: '业务线 A-2' },
                        ],
                    }],
                },
            };
        },
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
    assert.deepEqual(requestedEndpoints, []);
    assert.equal(metadata.fields[0]?.options, undefined);
    assert.equal(metadata.fields[0]?.optionsSearchable, false);

    const options = await metadata.loadFieldOptions('lead_business');
    const cachedOptions = await metadata.loadFieldOptions('lead_business');

    assert.deepEqual(requestedEndpoints, ['/api/businesses?spaceId=space-a']);
    assert.deepEqual(options, [{
        value: 'business-a',
        label: '业务线 A',
        children: [
            { value: 'business-a-1', label: '业务线 A-1', children: undefined },
            { value: 'business-a-2', label: '业务线 A-2', children: undefined },
        ],
    }]);
    assert.deepEqual(cachedOptions, options);
});

test('passes debounced field search keywords into value-provider endpoint placeholders', async () => {
    const searchableSchema: QueryPlatformSchema = {
        entity: 'bug',
        fieldGroups: [{
            dataType: 'enum',
            displayName: '选择',
            fields: [{
                key: 'requirement',
                label: '关联需求',
                dataType: 'enum',
                capability: {
                    filterable: true, filterUIVisible: true,
                    operators: [{ operator: 'equals', displayName: '等于' }],
                },
                valueProvider: {
                    endpoint: '/api/requirements?spaceId={spaceId}&title={title}',
                    optionMapping: {
                        listPath: '$.data.list[*]',
                        valuePath: 'id',
                        displayNamePath: 'title',
                    },
                },
            }],
        }],
    };
    const requestedEndpoints: string[] = [];
    const metadata = await loadQueryEntityMetadata('bug', 'space-a', {
        fetchSchema: async () => searchableSchema,
        fetchOptions: async (endpoint) => {
            requestedEndpoints.push(endpoint);
            return {
                data: {
                    list: [{
                        id: 'requirement-a',
                        title: '登录需求',
                    }],
                },
            };
        },
        fetchUsers: async () => ({ list: [], total: 0 }),
    });

    assert.equal(metadata.fields[0]?.optionsSearchable, true);
    assert.deepEqual(requestedEndpoints, []);

    const initialOptions = await metadata.loadFieldOptions('requirement');
    const searchedOptions = await metadata.loadFieldOptions('requirement', '  登录 需求  ');
    const cachedOptions = await metadata.loadFieldOptions('requirement', '登录 需求');
    await metadata.loadFieldOptions('requirement', '支付');

    assert.deepEqual(requestedEndpoints, [
        '/api/requirements?spaceId=space-a&title=',
        '/api/requirements?spaceId=space-a&title=%E7%99%BB%E5%BD%95%20%E9%9C%80%E6%B1%82',
        '/api/requirements?spaceId=space-a&title=%E6%94%AF%E4%BB%98',
    ]);
    assert.deepEqual(initialOptions, [{
        value: 'requirement-a',
        label: '登录需求',
        children: undefined,
    }]);
    assert.deepEqual(searchedOptions, initialOptions);
    assert.deepEqual(cachedOptions, initialOptions);
});

test('infers hierarchical field options when the response contains children but schema mapping is flat', async () => {
    const hierarchicalSchema: QueryPlatformSchema = {
        entity: 'requirement',
        fieldGroups: [{
            dataType: 'enum',
            displayName: '选择',
            fields: [{
                key: 'lead_business',
                label: '主导业务线',
                dataType: 'enum',
                capability: {
                    filterable: true, filterUIVisible: true,
                    operators: [{ operator: 'equals', displayName: '等于' }],
                },
                valueProvider: {
                    endpoint: '/api/businesses?spaceId={spaceId}',
                    optionMapping: {
                        listPath: '$.data.list[*]',
                        valuePath: 'id',
                        displayNamePath: 'name',
                    },
                },
            }],
        }],
    };
    const metadata = await loadQueryEntityMetadata('requirement', 'space-a', {
        fetchSchema: async () => hierarchicalSchema,
        fetchOptions: async () => ({
            list: [{
                id: 'business-a',
                name: '业务线 A',
                children: [{
                    id: 'business-a-1',
                    name: '业务线 A-1',
                    children: [{ id: 'business-a-1-1', name: '业务线 A-1-1' }],
                }],
            }],
        }),
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
    assert.equal(metadata.fields[0]?.options, undefined);
    const options = await metadata.loadFieldOptions('lead_business');

    assert.deepEqual(options, [{
        value: 'business-a',
        label: '业务线 A',
        children: [{
            value: 'business-a-1',
            label: '业务线 A-1',
            children: [{
                value: 'business-a-1-1',
                label: '业务线 A-1-1',
                children: undefined,
            }],
        }],
    }]);
});

test('keeps inactive business options marked and selectable in filters', async () => {
    const businessSchema: QueryPlatformSchema = { entity: 'project', fieldGroups: [{ dataType: 'enum', displayName: '业务线', fields: [{
        key: 'lead_business', label: '主导业务线', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] },
        valueProvider: { endpoint: '/api/businesses?spaceId={spaceId}', optionMapping: { listPath: '$.data.list[*]', valuePath: 'id', displayNamePath: 'name' } },
    }] }] };
    const metadata = await loadQueryEntityMetadata('project', 'space-a', {
        fetchSchema: async () => businessSchema,
        fetchOptions: async () => ({ data: { list: [{ id: 'parent', name: '父级', status: 'INACTIVE', children: [{ id: 'child-a', name: '子级 A', status: 'INACTIVE' }, { id: 'child-b', name: '子级 B', status: 'INACTIVE' }] }] } }),
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
    const options = await metadata.loadFieldOptions('lead_business');
    assert.equal(options.length, 1);
    const parent = options[0];
    for (const option of [parent, ...parent.children!]) {
        assert.equal(option.inactive, true);
        assert.equal(option.disabled, undefined);
    }
});

test('serializes mine fields with the implicit current-user value', () => {
    const result = buildRequirementSearchRequest({
        currentUserId: 'user-a',
        page: 1,
        pageSize: 20,
        config: {
            filter: {
                type: 'group',
                logic: 'and',
                children: [{ type: 'condition', field: 'mine_created', op: 'eq' }],
            },
        },
    }, fields);

    assert.deepEqual(result.request.filter, {
        field: 'mine_created',
        operator: 'equals',
        value: true,
    });
});

test('builds a nested Query Platform AST only from explicit filters, keyword and base view', () => {
    const result = buildRequirementSearchRequest({
        currentUserId: 'user-a',
        spaceId: 'space-a',
        page: 2,
        pageSize: 50,
        config: {
            baseView: 'participating',
            keyword: '支付',
            includeClosed: false,
            filter: {
                type: 'group',
                logic: 'or',
                children: [
                    { type: 'condition', field: 'status', op: 'eq', value: 'pending' },
                    { type: 'condition', field: 'created_at', op: 'gte', value: '2026-07-01T00:00:00.000Z' },
                ],
            },
            sort: [{ field: 'created_at', order: 'desc' }],
        },
    }, fields);

    assert.equal(result.unsupportedBaseView, false);
    assert.deepEqual(result.warnings, []);
    assert.equal(result.request.entity, 'requirement');
    assert.equal(result.request.spaceId, 'space-a');
    assert.deepEqual(result.request.sort, [{ key: 'created_at', direction: 'desc' }]);
    assert.equal(result.request.filter.logic, 'and');
    assert.equal(result.request.filter.children?.length, 3);
    const lastChild = result.request.filter.children?.[(result.request.filter.children?.length ?? 1) - 1];
    assert.deepEqual(lastChild, {
        field: 'mine_participated',
        operator: 'equals',
        value: true,
    });
});

test('marks unsupported system views instead of returning unfiltered data', () => {
    const result = buildRequirementSearchRequest({
        currentUserId: 'user-a',
        page: 1,
        pageSize: 20,
        config: { baseView: 'watching' },
    }, fields);

    assert.equal(result.unsupportedBaseView, true);
    assert.match(result.warnings[0] ?? '', /Schema/);
});

test('maps search rows directly without sending grouping through search', async () => {
    const calls: QueryPlatformSearchRequest[] = [];
    const query = createRequirementManagementQueryAdapter(fields, {
        search: async (payload) => {
            calls.push(payload);
            return {
                entity: 'requirement',
                pagination: {
                    page: 1,
                    pageSize: 20,
                    total: 3,
                    hasMore: false,
                },
                dicts: {
                    source: { customer: '客户反馈' },
                },
                items: [{
                    id: 'requirement-a',
                    requirement_no: 'REQ-001',
                    title: '查询结果',
                    projectName: '项目 A',
                    status: 'in_progress',
                    status_text: '验证进行中',
                    priority: 'P1',
                    members: [
                        {
                            roleKey: 'PM',
                            users: [{ userId: 'pm-a', username: 'Sara-PMO', avatarUrl: 'https://example.com/sara.png' }],
                        },
                        {
                            roleKey: 'PD',
                            users: [
                                { userId: 'pd-a', username: 'Zoran-PD' },
                                { userId: 'pd-b', userKey: 'Sylvia-PD' },
                            ],
                        },
                        {
                            roleKey: 'WBE',
                            users: [{ userId: 'dev-a', username: 'Jecky-WBE' }],
                        },
                        {
                            roleKey: 'QC',
                            users: [{ userId: 'qc-a', username: 'Joi-QC' }],
                        },
                    ],
                    nodeSchedules: [{
                        nodeTitle: '需求开发',
                        requirementNodeId: 'node-dev',
                        plannedStartAt: '2026-07-21T00:00:00Z',
                        plannedEndAt: '2026-07-26T00:00:00Z',
                        users: [{
                            id: 'dev-a',
                            username: 'Totoro-WBE',
                            avatarUrl: 'https://example.com/totoro.png',
                        }],
                    }],
                    updated_at: '2026-07-13T00:00:00Z',
                    source: 'customer',
                }],
            };
        },
    }, [{
        key: 'source',
        label: '需求来源',
        jsonPath: '$.source',
        dictKey: 'source',
    }]);

    const result = await query({
        page: 1,
        pageSize: 20,
        config: { groupBy: ['status'] },
    });

    assert.equal(calls.length, 1);
    assert.equal('groupBy' in (calls[0] ?? {}), false);
    assert.equal(result.list[0]?.requirementNo, 'REQ-001');
    assert.equal(result.list[0]?.statusText, '验证进行中');
    assert.equal(result.list[0]?.projectName, '项目 A');
    assert.equal(result.list[0]?.PM, 'Sara-PMO');
    assert.equal(result.list[0]?.PD, 'Zoran-PD、Sylvia-PD');
    assert.equal(result.list[0]?.DEV, 'Jecky-WBE');
    assert.equal(result.list[0]?.QC, 'Joi-QC');
    assert.deepEqual(result.list[0]?.participantIds, ['pm-a', 'pd-a', 'pd-b', 'dev-a', 'qc-a']);
    assert.equal(result.list[0]?.members?.[0]?.users[0]?.avatarUrl, 'https://example.com/sara.png');
    assert.deepEqual(result.list[0]?.nodeSchedules, [{
        nodeTitle: '需求开发',
        requirementNodeId: 'node-dev',
        plannedStartAt: '2026-07-21T00:00:00Z',
        plannedEndAt: '2026-07-26T00:00:00Z',
        users: [{
            id: 'dev-a',
            name: 'Totoro-WBE',
            avatarUrl: 'https://example.com/totoro.png',
        }],
    }]);
    assert.equal(result.list[0]?.queryColumnValues?.source, '客户反馈');
    assert.equal(result.groups, undefined, 'search does not manufacture grouped results; groups use the dedicated endpoint');
});

test('maps creation timestamps from both response conventions without substituting update time', async () => {
    for (const item of [
        { createdAt: '2026-07-10T02:06:40Z' },
        { created_at: '2026-07-10T02:06:40Z' },
        { createdAt: 1783649200 },
        { createdAt: 1783649200000 },
        {},
        { createdAt: 'invalid' },
    ]) {
        const query = createRequirementManagementQueryAdapter(fields, {
            search: async () => ({
                entity: 'requirement',
                pagination: { page: 1, pageSize: 20, total: 1, hasMore: false },
                items: [{ id: 'creation-time-test', updatedAt: '2026-07-13T00:00:00Z', ...item }],
            }),
        });
        const result = await query({ page: 1, pageSize: 20, config: {} });
        const valid = Object.values(item)[0] !== undefined && Object.values(item)[0] !== 'invalid';
        assert.equal(result.list[0]?.createdAt, valid ? Date.parse('2026-07-10T02:06:40Z') : 0);
        assert.notEqual(result.list[0]?.createdAt, result.list[0]?.updatedAt);
    }
});

test('serializes a saved space view using the deployed DTO contract', () => {
    const payload = buildCreateViewPayload({
        name: '  本周需求  ',
        visibility: 'space',
        spaceId: 'space-a',
        nav: { pinned: true, scope: 'space' },
        collaborators: [{ type: 'user', id: 'user-a', name: 'Alice', role: 'editor' }],
        config: {
            keyword: '支付',
            filter: {
                type: 'group',
                logic: 'and',
                children: [{ type: 'condition', field: 'status', op: 'in', value: ['pending'] }],
            },
            groupBy: ['status'],
            sort: [{ field: 'created_at', order: 'desc' }],
            columns: {
                visible: ['title', 'status'],
                order: ['status', 'title', 'priority'],
                widths: {},
            },
        },
    }, {
        currentUserId: 'owner-a',
        spaceId: 'space-a',
    }, fields);

    assert.equal(payload.name, '本周需求');
    assert.equal(payload.entity, 'requirement');
    assert.equal(payload.scope, 'space');
    assert.equal(payload.visibility, 'all');
    assert.deepEqual(payload.filter, {
        field: 'status',
        operator: 'in',
        value: ['pending'],
    });
    assert.deepEqual(payload.groupBy, [{ key: 'status' }]);
    assert.deepEqual(payload.columns, ['status', 'title']);
    assert.deepEqual(payload.readUserIds, ['user-a']);
    assert.deepEqual(payload.writeUserIds, ['user-a']);
});

test('uses filter leaf dicts for display without sending them back when saving', () => {
    const projectFields = [...fields, {
        key: 'project',
        label: '所属项目',
        type: 'relation' as const,
        operators: ['in' as const],
        optionsLoadable: true,
    }];
    const view = mapQueryViewDto({
        id: 'project-filter-view',
        name: '项目筛选视图',
        entity: 'requirement',
        scope: 'space',
        visibility: 'all',
        spaceId: 'space-a',
        pageSize: 20,
        filter: {
            field: 'project',
            operator: 'in',
            value: ['project-a', 'project-b'],
            dicts: {
                'project-a': '项目 A',
                'project-b': '项目 B',
            },
        },
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-01T00:00:00Z',
    }, { currentUserId: 'owner-a', spaceId: 'space-a' });

    assert.deepEqual(view.config.filter?.children[0], {
        type: 'condition',
        field: 'project',
        op: 'in',
        value: ['project-a', 'project-b'],
        dicts: {
            'project-a': '项目 A',
            'project-b': '项目 B',
        },
        backendOperator: 'in',
        renderError: undefined,
    });

    const payload = buildCreateViewPayload({
        name: '项目筛选视图',
        visibility: 'space',
        spaceId: 'space-a',
        config: view.config,
    }, {
        currentUserId: 'owner-a',
        spaceId: 'space-a',
    }, projectFields);

    assert.deepEqual(payload.filter, {
        field: 'project',
        operator: 'in',
        value: ['project-a', 'project-b'],
    });
});

test('serializes a personal view under the current space', () => {
    const payload = buildCreateViewPayload({
        name: '我的需求',
        visibility: 'space',
        nav: { pinned: true, scope: 'personal' },
        config: {},
    }, {
        currentUserId: 'owner-a',
        spaceId: 'space-a',
    }, fields);

    assert.equal(payload.scope, 'personal');
    assert.equal(payload.spaceId, 'space-a');
});

test('serializes project and bug list column settings merged by the legacy toolbar', () => {
    const cases = [
        {
            queryEntity: 'project',
            order: ['name', 'status', 'priority'],
            visible: ['name', 'priority'],
            expected: ['name', 'priority'],
        },
        {
            queryEntity: 'bug',
            order: ['bugNo', 'title', 'severity', 'status'],
            visible: ['bugNo', 'title', 'status'],
            expected: ['bugNo', 'title', 'status'],
        },
    ];

    cases.forEach(({ queryEntity, order, visible, expected }) => {
        const config = applyEntityViewConfigPatch({
            baseView: 'all',
            sort: [{ field: 'updated_at', order: 'desc' }],
        }, {
            columns: {
                order,
                visible,
                widths: Object.fromEntries(order.map((key) => [key, 240])),
            },
        });
        const payload = buildCreateViewPayload({
            entity: queryEntity === 'project' ? 'projects' : 'bugs',
            spaceId: 'space-a',
            name: `${queryEntity} 视图`,
            visibility: 'private',
            collaborators: [],
            nav: { pinned: true, scope: 'personal' },
            config,
        }, {
            currentUserId: 'owner-a',
            spaceId: 'space-a',
        }, [], queryEntity);

        assert.deepEqual(payload.columns, expected);
    });
});

test('personal views show private visibility even when legacy visibility is all', () => {
    const view = mapQueryViewDto({
        id: 'view-a',
        name: '个人导航公开视图',
        entity: 'requirement',
        scope: 'personal',
        visibility: 'all',
        spaceId: 'space-a',
        pageSize: 20,
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-01T00:00:00Z',
    }, { currentUserId: 'owner-a', spaceId: 'space-a' });

    assert.equal(view.visibility, 'private');
    assert.equal(view.nav?.scope, 'personal');
});

test('serializes specified-view members as read-only users', () => {
    const payload = buildCreateViewPayload({
        name: '指定成员视图',
        visibility: 'specified',
        spaceId: 'space-a',
        nav: { pinned: true, scope: 'personal' },
        collaborators: [
            { type: 'user', id: 'editor-a', name: 'Editor', role: 'editor' },
            { type: 'user', id: 'viewer-a', name: 'Viewer', role: 'viewer' },
        ],
        config: {},
    }, {
        currentUserId: 'owner-a',
        spaceId: 'space-a',
    }, fields);

    assert.equal(payload.scope, 'personal');
    assert.equal(payload.spaceId, 'space-a');
    assert.equal(payload.visibility, 'custom');
    assert.deepEqual(payload.readUserIds, ['viewer-a', 'editor-a']);
    assert.deepEqual(payload.writeUserIds, ['editor-a']);
});

test('maps view scope, collaborators and backend visibility permissions', () => {
    const dto: QueryViewDto = {
        id: 'view-a',
        name: '空间需求',
        entity: 'requirement',
        enableWrite: true,
        scope: 'space',
        visibility: 'custom',
        spaceId: 'space-a',
        filter: { field: 'status', operator: 'equals', value: 'pending' },
        groupBy: [],
        sort: [],
        columns: ['title', 'status'],
        pageSize: 20,
        readUsers: [{ id: 'viewer-a', username: 'Viewer', avatarUrl: 'https://example.com/viewer.png' }],
        writeUsers: [{ id: 'editor-a', username: 'Editor', avatarUrl: 'https://example.com/editor.png' }],
        creator: {
            id: 'owner-a',
            userKey: 'sally-qc',
            username: 'Sally_Z-GROWTH-QC-RDJ',
            avatarUrl: 'https://example.com/sally.png',
            department: 'GT Global / RDJ / QC',
        },
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-02T00:00:00Z',
    };

    const editorView = mapQueryViewDto(dto, { currentUserId: 'editor-a' });
    assert.equal(editorView.visibility, 'specified');
    assert.equal(editorView.enableWrite, true);
    assert.equal(editorView.editable, true);
    assert.equal(editorView.permissions?.canChangeVisibility, true);
    assert.equal(editorView.deletable, true);
    assert.equal(editorView.ownerUserId, 'owner-a');
    assert.equal(editorView.ownerName, 'Sally_Z-GROWTH-QC-RDJ');
    assert.equal(editorView.ownerAvatarUrl, 'https://example.com/sally.png');
    assert.equal(editorView.collaborators?.find((member) => member.id === 'editor-a')?.avatarUrl, 'https://example.com/editor.png');
    assert.equal(editorView.collaborators?.find((member) => member.id === 'viewer-a')?.avatarUrl, 'https://example.com/viewer.png');
    assert.deepEqual(editorView.config.columns?.visible, ['title', 'current_visible_node']);

    const ownerView = mapQueryViewDto(dto, { currentUserId: 'owner-a', currentUserName: 'Owner' });
    assert.equal(ownerView.permissions?.canChangeVisibility, true);
    assert.equal(ownerView.deletable, true);

    const backendReadOnlyView = mapQueryViewDto({
        ...dto,
        enableWrite: false,
        permissions: {
            canEdit: true,
            canDelete: true,
            canChangeVisibility: false,
        },
    }, { currentUserId: 'owner-a', currentUserName: 'Owner' });
    assert.equal(backendReadOnlyView.editable, true);
    assert.equal(backendReadOnlyView.deletable, true);
    assert.equal(backendReadOnlyView.enableWrite, false);
    assert.equal(backendReadOnlyView.permissions?.canChangeVisibility, false);

    const missingEnableWriteView = mapQueryViewDto({
        ...dto,
        enableWrite: undefined,
    }, { currentUserId: 'owner-a', currentUserName: 'Owner' });
    assert.equal(missingEnableWriteView.editable, false);
    assert.equal(missingEnableWriteView.deletable, false);
    assert.equal(missingEnableWriteView.permissions?.canChangeVisibility, false);
});

test('keeps unsupported backend filters visible and round-trips their raw DTO values', () => {
    const view = mapQueryViewDto({
        id: 'legacy-view',
        name: '旧筛选视图',
        entity: 'requirement',
        scope: 'space',
        visibility: 'all',
        spaceId: 'space-a',
        pageSize: 20,
        filter: {
            logic: 'and',
            children: [
                { field: 'legacy_status', operator: 'equals', value: 'pending' },
                { field: 'status', operator: 'legacy_equals', value: 'completed' },
                { operator: 'equals', value: 'missing-field' },
            ],
        },
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-01T00:00:00Z',
    }, { currentUserId: 'owner-a' });

    const conditions = view.config.filter?.children;
    assert.equal(conditions?.length, 3);
    assert.deepEqual(conditions?.[0], {
        type: 'condition',
        field: 'legacy_status',
        op: 'eq',
        value: 'pending',
        backendOperator: 'equals',
        renderError: undefined,
    });
    assert.deepEqual(conditions?.[1], {
        type: 'condition',
        field: 'status',
        op: 'eq',
        value: 'completed',
        backendOperator: 'legacy_equals',
        renderError: '后端操作符“legacy_equals”暂不受前端支持',
    });
    assert.deepEqual(conditions?.[2], {
        type: 'condition',
        field: '',
        op: 'eq',
        value: 'missing-field',
        backendOperator: 'equals',
        renderError: '后端筛选条件缺少字段标识',
    });

    const result = buildRequirementSearchRequest({
        page: 1,
        pageSize: 20,
        config: { filter: view.config.filter },
    }, fields);

    assert.deepEqual(result.request.filter, {
        logic: 'and',
        children: [
            { field: 'legacy_status', operator: 'equals', value: 'pending' },
            { field: 'status', operator: 'legacy_equals', value: 'completed' },
        ],
    });
    assert.equal(result.warnings.length, 3);
});

test('loads all accessible entity view types with one space request', async () => {
    const personalProjectView: QueryViewDto = {
        id: 'project-view',
        name: '我的项目',
        entity: 'project',
        scope: 'personal',
        visibility: 'custom',
        pageSize: 20,
        filter: {},
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-01T00:00:00Z',
    };
    const spaceViews: QueryViewDto[] = [
        {
            ...personalProjectView,
            id: 'requirement-view',
            name: '空间需求',
            entity: 'requirement',
            scope: 'space',
            visibility: 'all',
            spaceId: 'space-a',
        },
        {
            ...personalProjectView,
            id: 'bug-view',
            name: '空间 Bug',
            entity: 'bug',
            scope: 'space',
            visibility: 'all',
            spaceId: 'space-a',
        },
    ];
    const requests: Array<{ entity?: string; spaceId: string }> = [];
    const store = createAllQueryEntityViewStore({
        fetchViews: async (params) => {
            requests.push(params);
            return [personalProjectView, ...spaceViews];
        },
        createView: async () => personalProjectView,
        patchView: async () => personalProjectView,
        deleteView: async () => undefined,
    });

    const views = await store.fetch({ currentUserId: 'owner-a', spaceId: 'space-a' });

    assert.deepEqual(requests, [{ spaceId: 'space-a' }]);
    assert.deepEqual(views.map((view) => view.entity), ['projects', 'requirements', 'bugs']);
});

test('creates a selected data source through the same saved-view store contract', async () => {
    let createdPayload: QueryViewWritePayload | undefined;
    const createdDto: QueryViewDto = {
        id: 'bug-view',
        name: '我的 Bug',
        entity: 'bug',
        scope: 'space',
        visibility: 'custom',
        spaceId: 'space-a',
        pageSize: 20,
        columns: ['title', 'status'],
        filter: {},
        enableWrite: true,
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-01T00:00:00Z',
    };
    const store = createAllQueryEntityViewStore({
        fetchViews: async () => [],
        createView: async (payload) => {
            createdPayload = payload;
            return createdDto;
        },
        patchView: async () => createdDto,
        deleteView: async () => undefined,
    });

    const view = await store.create({
        entity: 'bugs',
        spaceId: 'space-a',
        name: '我的 Bug',
        visibility: 'specified',
        nav: { pinned: true, scope: 'space' },
        collaborators: [
            { type: 'user', id: 'editor-a', role: 'editor' },
            { type: 'user', id: 'viewer-a', role: 'viewer' },
        ],
        config: {
            columns: {
                visible: ['title', 'status'],
                order: ['title', 'status'],
                widths: {},
            },
            pageSize: 20,
        },
    }, {
        currentUserId: 'owner-a',
        spaceId: 'space-a',
    });

    assert.deepEqual(createdPayload, {
        name: '我的 Bug',
        entity: 'bug',
        scope: 'space',
        visibility: 'custom',
        spaceId: 'space-a',
        spaceIds: ['space-a'],
        filter: {},
        groupBy: [],
        sort: [],
        columns: ['title', 'status'],
        pageSize: 20,
        readUserIds: ['viewer-a', 'editor-a'],
        writeUserIds: ['editor-a'],
    });
    assert.equal(view.entity, 'bugs');
});

test('loads an entity list views with one entity-and-space request', async () => {
    const requests: Array<{ entity?: string; spaceId: string }> = [];
    const view: QueryViewDto = {
        id: 'requirement-view',
        name: '我的需求',
        entity: 'requirement',
        scope: 'personal',
        visibility: 'custom',
        spaceId: 'space-a',
        pageSize: 20,
        filter: {},
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-01T00:00:00Z',
    };
    const store = createQueryEntityViewStore('requirement', 'requirements', [], [], {
        fetchViews: async (params) => {
            requests.push(params);
            return [view];
        },
        createView: async () => view,
        patchView: async () => view,
        deleteView: async () => undefined,
    });

    const views = await store.fetch({ currentUserId: 'owner-a', spaceId: 'space-a' });

    assert.deepEqual(requests, [{ entity: 'requirement', spaceId: 'space-a' }]);
    assert.deepEqual(views.map((item) => item.id), ['requirement-view']);
});

test('lets read-only viewers preserve filters without sending protected visibility fields', () => {
    const currentView = mapQueryViewDto({
        id: 'view-a',
        name: '协作视图',
        entity: 'requirement',
        scope: 'space',
        visibility: 'custom',
        spaceId: 'space-a',
        filter: {},
        groupBy: [],
        sort: [],
        columns: [],
        pageSize: 20,
        writeUsers: [{ id: 'editor-a', username: 'Editor' }],
        permissions: {
            canEdit: true,
            canDelete: false,
            canChangeVisibility: false,
        },
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-02T00:00:00Z',
    }, { currentUserId: 'editor-a' });

    const payload = buildPatchViewPayload({
        name: currentView.name,
        visibility: currentView.visibility,
        collaborators: currentView.collaborators,
        spaceId: currentView.spaceId,
        config: {
            keyword: '不会保存的工具栏搜索',
            filter: {
                type: 'group',
                logic: 'and',
                children: [{ type: 'condition', field: 'title', op: 'contains', value: '支付' }],
            },
        },
    }, { currentUserId: 'editor-a', spaceId: 'space-a' }, fields, currentView);

    assert.equal(payload.visibility, undefined);
    assert.equal(payload.scope, undefined);
    assert.equal(payload.spaceId, 'space-a');
    assert.equal(payload.readUserIds, undefined);
    assert.equal(payload.writeUserIds, undefined);
    assert.equal(payload.filter?.field, 'title');
    assert.throws(() => buildPatchViewPayload({
        visibility: 'private',
    }, { currentUserId: 'editor-a', spaceId: 'space-a' }, fields, currentView), /无编辑权限/);
});

test('keeps the space ID and existing members when moving a view to personal scope', () => {
    const currentView = mapQueryViewDto({
        id: 'view-a',
        name: '空间视图',
        entity: 'requirement',
        enableWrite: true,
        scope: 'space',
        visibility: 'all',
        spaceId: 'space-a',
        pageSize: 20,
        filter: {},
        created_by: 'owner-a',
        createdAt: '2026-07-01T00:00:00Z',
        updatedAt: '2026-07-02T00:00:00Z',
    }, { currentUserId: 'owner-a' });

    const payload = buildPatchViewPayload({
        nav: { pinned: true, scope: 'personal' },
        spaceId: 'space-a',
    }, { currentUserId: 'owner-a', spaceId: 'space-a' }, fields, currentView);

    assert.equal(payload.scope, 'personal');
    assert.equal(payload.visibility, undefined);
    assert.equal(payload.spaceId, 'space-a');
    assert.equal(payload.readUserIds, undefined);
    assert.equal(payload.writeUserIds, undefined);
});


test('fixed columns survive saved view create, patch and DTO reads including explicit unpin-all', () => {
    for (const fixedLeft of [[], ['title']]) {
        const config = { columns: { visible: ['title', 'status'], order: ['title', 'status'], widths: {}, fixedLeft } };
        const context = { currentUserId: 'owner-a', spaceId: 'space-a' };
        const created = buildCreateViewPayload({ name: 'Pinned view', visibility: 'private', spaceId: 'space-a', nav: { pinned: true, scope: 'personal' }, config }, context, fields);
        assert.deepEqual(created.fixedLeft, fixedLeft);
        const patched = buildPatchViewPayload({ config }, context, fields);
        assert.deepEqual(patched.fixedLeft, fixedLeft);
        const dto = { ...created, id: 'view-pin', createdAt: '', updatedAt: '', scope: 'personal', visibility: 'custom' } as QueryViewDto;
        assert.deepEqual(mapQueryViewDto(dto, context).config.columns?.fixedLeft, fixedLeft);
    }
});
test('round-trips team viewer permissions through create, edit and save-as contracts', () => {
    const collaborators = [{ type: 'group' as const, id: 'team-a', name: '研发团队', role: 'viewer' as const }];
    const created = buildCreateViewPayload({ name: '团队看板', visibility: 'specified', collaborators, config: {}, nav: { scope: 'space', pinned: false } }, { spaceId: 'owner' }, []);
    assert.deepEqual(created.readGroupIds, ['team-a']);
    assert.deepEqual(created.readUserIds, []);
    const view = mapQueryViewDto({ id: 'view', name: '团队看板', entity: 'requirement', scope: 'space', visibility: 'custom', createdAt: 1, updatedAt: 1, enableWrite: true, permissions: { canChangeVisibility: true }, readGroups: [{ id: 'team-a', name: '研发团队' }] }, { spaceId: 'owner' }, new Map());
    assert.deepEqual(view.collaborators, collaborators);
    const patch = buildPatchViewPayload({ collaborators: [] }, { spaceId: 'owner' }, [], view);
    assert.deepEqual(patch.readGroupIds, []);
    assert.deepEqual(buildSaveAsViewCollaboratorPayload(collaborators).readGroupIds, ['team-a']);
});

test('keeps the owning space independent when only the source is visible', () => {
    const management = { ...defaultViewSettings(), folderId: 'folder', sourceSpaceId: 'source' };
    const created = buildCreateViewPayload({ management, name: '独立空间', visibility: 'space', config: {}, spaceIds: ['source'] }, { spaceId: 'owner' }, []);
    assert.equal(created.spaceId, 'owner');
    assert.deepEqual(created.spaceIds, ['source']);
    const view = mapQueryViewDto({ id: 'v', name: '独立空间', entity: 'requirement', management, spaceId: 'owner', spaceIds: ['owner', 'source'], scope: 'space', visibility: 'all', createdAt: 1, updatedAt: 1 }, { spaceId: 'owner' });
    const patch = buildPatchViewPayload({ management, spaceIds: ['source'] }, { spaceId: 'owner' }, [], view);
    assert.equal(patch.spaceId, 'owner');
    assert.deepEqual(patch.spaceIds, ['source']);
});

test.each([
    ['requirement', 'ui', false],
    ['requirement', 'ui', true],
    ['mission', 'assignee_user', false],
] as const)('reopens saved %s groups by %s and passes individual paths (person filter: %s)', (entity, personField, filterAssigned) => {
    const fields = mapQuerySchemaToFields({
        entity,
        fieldGroups: [
            { dataType: 'user', displayName: '人员', fields: [{ key: personField, label: '人员', dataType: 'user', capability: {
                filterable: true, groupable: true, operators: [{ operator: 'equals' }, { operator: 'is_not_empty' }],
            } }] },
            { dataType: 'date', displayName: '日期', fields: [{ key: 'completed_at', label: '完成时间', dataType: 'date', capability: {
                filterable: true, operators: [{ operator: 'between' }],
            } }] },
        ],
    });
    const filter: QueryPlatformFilterNode = { logic: 'and', children: [
        { field: personField, operator: 'is_not_empty' },
        { field: 'completed_at', operator: 'between', value: ['2026-09-01', '2026-11-09'] },
    ] };
    const view = mapQueryViewDto({
        id: 'saved-people-view', name: '人员分组', entity, scope: 'space', visibility: 'all',
        createdAt: 1, updatedAt: 1, filter: filterAssigned ? filter : undefined, groupBy: [{ key: personField }],
    }, { spaceId: 'owner' }, new Map(), entity === 'mission' ? 'tasks' : 'requirements');
    const config = view.config;
    const viewRequest = { config, spaceIds: ['source'], groupMode: 'combination' as const };
    const groups = buildQueryEntityGroupsRequest(entity, viewRequest, fields).request;
    assert.deepEqual(groups.groupBy, [{ key: personField }]);
    assert.deepEqual(groups.filter, filterAssigned ? filter : {});

    const tree = resolveEntityGroupTree([
        { key: personField, value: ['u1'], count: 5 },
        { key: personField, value: ['u2'], count: 1 },
        ...(filterAssigned ? [] : [{ key: personField, value: [], count: 2 }]),
    ], { [personField]: { u1: 'Achilles', u2: 'Chester' } }, fields);
    assert.deepEqual(tree.map(({ label, count }) => [label, count]), [
        ['Achilles', 5], ['Chester', 1], ...(filterAssigned ? [] : [['未设置', 2]]),
    ]);
    for (const group of tree) {
        const leaf = buildQueryEntitySearchRequest(entity, {
            ...viewRequest, groupPath: group.path, pageSize: 20, cursor: 'next',
        }, fields).request;
        assert.deepEqual(leaf.filter, groups.filter);
        assert.deepEqual(leaf.groupPath, [{ key: personField, value: group.value }]);
        assert.equal(leaf.groupMode, groups.groupMode);
        assert.equal(leaf.cursor, 'next');
    }
});

test('view combination grouping preserves related schema fields and exact cursor paths at three levels', () => {
    const groupSchema: QueryPlatformSchema = { entity: 'requirement', fieldGroups: [{ dataType: 'enum', displayName: '枚举', fields: ['view_task__status', 'view_bug__status', 'view_project__status'].map((key) => ({ key, label: key, dataType: 'enum', capability: { filterable: false, groupable: true, operators: [] } })) }] };
    const fields = mapQuerySchemaToFields(groupSchema);
    assert.equal(fields.length, 3);
    assert.equal(fields[0].groupOnly, true);
    const path = [{ key: fields[0].key, value: ['pending', 'completed'] }];
    const groupBy = fields.map((field) => field.key);
    const request = { config: { groupBy }, groupMode: 'combination' as const, groupPath: path, spaceIds: ['source'], pageSize: 20, cursor: 'next' };
    const search = buildQueryEntitySearchRequest('requirement', request, fields).request;
    assert.deepEqual(search.groupPath, path);
    assert.equal(search.cursor, 'next');
    assert.equal(search.groupMode, 'combination');
    const group = buildQueryEntityGroupsRequest('requirement', { config: request.config, spaceIds: request.spaceIds, groupMode: request.groupMode }, fields).request;
    assert.equal(group.groupBy.length, 3);
    assert.equal(group.groupMode, 'combination');
    const saved = buildPatchViewPayload({ config: request.config }, { spaceId: 'owner' }, fields, undefined, 'requirement');
    assert.deepEqual(saved.groupBy, group.groupBy);
});


test('maps related child schemas and loads options with a parent-qualified key', async () => {
    const relatedSchema: QueryPlatformSchema = { entity: 'requirement', fieldGroups: [{ dataType: 'relation', displayName: '关联', fields: [{
        key: 'related_bugs', label: '关联 BUG', dataType: 'relation', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'any' }, { operator: 'none' }, { operator: 'all' }, { operator: 'is_empty' }] },
        related: { entity: 'bug', fields: [{ key: 'status', label: '状态', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] }, valueProvider: { endpoint: '/api/query/options?entity=bug&fieldKey=status', optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' } } }] },
    }] }] };
    const calls: string[] = [];
    const metadata = await loadQueryEntityMetadata('requirement', 's', {
        fetchSchema: async () => relatedSchema,
        fetchOptions: async (endpoint) => { calls.push(endpoint); return { items: [{ value: 'open', displayName: '未关闭' }] }; },
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
    assert.equal(metadata.fields[0].related?.entity, 'bug');
    assert.deepEqual(metadata.fields[0].operators, ['any', 'none', 'all', 'empty']);
    assert.equal(metadata.fields[0].related?.fields[0].key, 'status');
    assert.deepEqual(await metadata.loadFieldOptions('related_bugs.status'), [{ value: 'open', label: '未关闭', children: undefined }]);
    assert.deepEqual(calls, ['/api/query/options?entity=bug&fieldKey=status']);
});

test('workflow and repair task filters use task fields and round-trip through save, search and groups', async () => {
    for (const entity of ['requirement', 'bug']) {
        const key = entity === 'bug' ? 'repair_tasks' : 'workflow_tasks';
        const taskSchema: QueryPlatformSchema = { entity, fieldGroups: [{ dataType: 'relation', displayName: '关联', fields: [{
            key, label: entity === 'bug' ? 'BUG 修复任务' : '需求流程任务', dataType: 'relation', capability: { filterable: true, filterUIVisible: true, operators: ['any', 'none', 'all', 'is_empty', 'is_not_empty'].map((operator) => ({ operator })) }, related: { entity: 'workflow_task', fields: [
                { key: 'status', label: '任务状态', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] }, valueProvider: { endpoint: '/api/query/options?entity=workflow_task&fieldKey=status', optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' } } },
                { key: 'assignee_user', label: '任务经办人', dataType: 'user', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] } },
                { key: 'estimate_days', label: '预估工期（天）', dataType: 'other', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'between' }] } },
                { key: 'planned_end_at', label: '计划结束时间', dataType: 'timestamptz', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'between' }] } },
            ] } }] }] };
        const calls: string[] = [];
        const metadata = await loadQueryEntityMetadata(entity, 's', { fetchSchema: async () => taskSchema, fetchOptions: async (url) => { calls.push(url); return { items: [{ value: 'skipped', displayName: '已跳过' }] }; }, fetchUsers: async () => ({ list: [], total: 0 }) });
        assert.deepEqual(metadata.fields[0].related?.fields.map((field) => field.type), ['enum', 'user', 'number', 'date']);
        assert.equal(metadata.fields[0].related?.fields[3].dateType, 'timestamptz');
        assert.equal((await metadata.loadFieldOptions(`${key}.status`))[0].label, '已跳过');
        assert.deepEqual(calls, ['/api/query/options?entity=workflow_task&fieldKey=status']);
        const config = { filter: { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: key, op: 'all' as const, value: { type: 'group', logic: 'and', children: [
            { type: 'condition', field: 'status', op: 'eq', value: 'completed' },
            { type: 'condition', field: 'assignee_user', op: 'eq', value: 'u1' },
            { type: 'condition', field: 'estimate_days', op: 'between', value: [1, 3] },
            { type: 'condition', field: 'planned_end_at', op: 'between', value: ['2026-10-23T02:00:00Z', '2026-10-24T02:00:00Z'] },
        ] } }] } };
        const saved = buildPatchViewPayload({ config }, { spaceId: 's' }, metadata.fields, undefined, entity);
        assert.equal(saved.filter?.field, key);
        assert.equal(saved.filter?.operator, 'all');
        const reopened = mapQueryViewDto({ id: 'v', name: '任务筛选', entity, scope: 'space', visibility: 'all', createdAt: 1, updatedAt: 1, filter: saved.filter }, { spaceId: 's' }, new Map(), entity === 'bug' ? 'bugs' : 'requirements');
        const search = buildQueryEntitySearchRequest(entity, { config: reopened.config, spaceIds: ['s'], pageSize: 20 }, metadata.fields);
        const groups = buildQueryEntityGroupsRequest(entity, { config: reopened.config, spaceIds: ['s'] }, metadata.fields);
        assert.deepEqual(search.warnings, []);
        assert.deepEqual(search.request.filter, saved.filter);
        assert.deepEqual(groups.request.filter, saved.filter);
    }
});

test('node aggregate predicates retain node scope, node statuses and owner collections in saved queries', async () => {
    const nodeSchema: QueryPlatformSchema = { entity: 'requirement', fieldGroups: [{ dataType: 'relation', displayName: '关联', fields: [{
        key: 'related_nodes', label: '需求节点', dataType: 'relation', capability: { filterable: true, filterUIVisible: true, operators: ['any', 'none', 'all', 'is_empty', 'is_not_empty'].map((operator) => ({ operator })) }, related: { entity: 'requirement_node', fields: [
            { key: 'title', label: '节点名称', dataType: 'text', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'contains' }] } },
            { key: 'status', label: '节点状态', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'in' }] }, valueProvider: { endpoint: '/api/query/options?entity=requirement_node&fieldKey=status', optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' } } },
            { key: 'assignee_user', label: '节点负责人', dataType: 'user', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] } },
            { key: 'schedule_users', label: '排期负责人', dataType: 'user', capability: { filterable: true, filterUIVisible: true, operators: ['contains_all', 'set_equals', 'is_empty'].map((operator) => ({ operator })) } },
            { key: 'schedule_start_at', label: '排期开始时间', dataType: 'timestamptz', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'is_empty' }] } },
            { key: 'schedule_end_at', label: '排期结束时间', dataType: 'timestamptz', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'lte' }] } },
        ] } }] }] };
    const calls: string[] = [];
    const metadata = await loadQueryEntityMetadata('requirement', 's', { fetchSchema: async () => nodeSchema, fetchOptions: async (url) => { calls.push(url); return { items: [{ value: 'active', displayName: '进行中' }, { value: 'terminated', displayName: '已终止' }] }; }, fetchUsers: async () => ({ list: [], total: 0 }) });
    const children = metadata.fields[0].related!.fields;
    assert.deepEqual(children.find((field) => field.key === 'schedule_users')?.operators, ['containsAll', 'setEquals', 'empty']);
    assert.equal(children.find((field) => field.key === 'schedule_end_at')?.dateType, 'timestamptz');
    assert.equal((await metadata.loadFieldOptions('related_nodes.status'))[1].value, 'terminated');
    assert.deepEqual(calls, ['/api/query/options?entity=requirement_node&fieldKey=status']);
    const config = { filter: { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'related_nodes', op: 'all' as const, value: { type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'title', op: 'contains', value: '开发' },
        { type: 'condition', field: 'status', op: 'in', value: ['active', 'skipped', 'terminated'] },
        { type: 'condition', field: 'schedule_users', op: 'containsAll', value: ['u1', 'u2', 'u1'] },
        { type: 'condition', field: 'schedule_start_at', op: 'empty' },
        { type: 'condition', field: 'schedule_end_at', op: 'lte', value: '2026-10-23T02:00:00Z' },
    ] } }] } };
    const saved = buildPatchViewPayload({ config }, { spaceId: 's' }, metadata.fields);
    const target = saved.filter?.value as { children: Array<{ field: string; operator: string; value?: unknown }> };
    assert.equal(saved.filter?.field, 'related_nodes');
    assert.equal(saved.filter?.operator, 'all');
    assert.deepEqual(target.children[2], { field: 'schedule_users', operator: 'contains_all', value: ['u1', 'u2'] });
    assert.deepEqual(target.children[3], { field: 'schedule_start_at', operator: 'is_empty' });
    const reopened = mapQueryViewDto({ id: 'v', name: '节点筛选', entity: 'requirement', scope: 'space', visibility: 'all', createdAt: 1, updatedAt: 1, filter: saved.filter }, { spaceId: 's' });
    const search = buildQueryEntitySearchRequest('requirement', { config: reopened.config, spaceIds: ['s'], pageSize: 20 }, metadata.fields);
    const groups = buildQueryEntityGroupsRequest('requirement', { config: reopened.config, spaceIds: ['s'] }, metadata.fields);
    assert.deepEqual(search.warnings, []);
    assert.deepEqual(search.request.filter, saved.filter);
    assert.deepEqual(groups.request.filter, saved.filter);
});

test('feedback and same-entity predicates keep target option scopes and round-trip without relation traversal', async () => {
    const cases = [
        { entity: 'feedback', frontend: 'feedbacks' as const, key: 'linked_requirements', label: '关联需求', target: 'requirement', name: 'title', status: 'completed' },
        { entity: 'feedback', frontend: 'feedbacks' as const, key: 'linked_bugs', label: '关联 BUG', target: 'bug', name: 'title', status: 'closed' },
        { entity: 'requirement', frontend: 'requirements' as const, key: 'related_requirements', label: '关联需求', target: 'requirement', name: 'title', status: 'completed' },
        { entity: 'project', frontend: 'projects' as const, key: 'related_projects', label: '关联项目', target: 'project', name: 'name', status: 'closed' },
    ];
    for (const item of cases) {
        const relation = (key: string, label: string, target: string) => ({ key, label, dataType: 'relation', capability: { filterable: true, filterUIVisible: true, operators: ['any', 'none', 'all', 'is_empty', 'is_not_empty'].map((operator) => ({ operator })) }, related: { entity: target, fields: [
            { key: item.name, label: '目标名称', dataType: 'text', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'contains' }] } },
            { key: 'status', label: '目标状态', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, operators: [{ operator: 'equals' }] }, valueProvider: { endpoint: `/api/query/options?entity=${target}&fieldKey=status`, optionMapping: { listPath: '$.items[*]', valuePath: 'value', displayNamePath: 'displayName' } } },
        ] } });
        const relatedFields = [relation(item.key, item.label, item.target)];
        if (item.entity === 'project') relatedFields.push(relation('related_requirements', '下属需求', 'requirement'));
        const calls: string[] = [];
        const metadata = await loadQueryEntityMetadata(item.entity, 's', { fetchSchema: async () => ({ entity: item.entity, fieldGroups: [{ dataType: 'relation', displayName: '关联', fields: relatedFields }] }), fetchOptions: async (url) => { calls.push(url); return { items: [{ value: item.status, displayName: '目标状态' }] }; }, fetchUsers: async () => ({ list: [], total: 0 }) });
        assert.equal(metadata.fields[0].label, item.label);
        assert.equal(metadata.fields[0].related?.entity, item.target);
        await metadata.loadFieldOptions(`${item.key}.status`);
        assert.equal(calls[0], `/api/query/options?entity=${item.target}&fieldKey=status`);
        if (item.entity === 'project') {
            await metadata.loadFieldOptions('related_requirements.status');
            assert.equal(calls[1], '/api/query/options?entity=requirement&fieldKey=status');
            assert.deepEqual(metadata.fields.map((field) => field.label), ['关联项目', '下属需求']);
        }
        for (const op of ['any', 'none', 'all', 'empty', 'notEmpty'] as const) {
            const config = { filter: { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: item.key, op, value: { type: 'group', logic: 'and', children: [
                { type: 'condition', field: item.name, op: 'contains', value: '支付' }, { type: 'condition', field: 'status', op: 'eq', value: item.status },
            ] } }] } };
            const saved = buildPatchViewPayload({ config }, { spaceId: 's' }, metadata.fields, undefined, item.entity);
            assert.equal(saved.filter?.field, item.key);
            if (op === 'empty' || op === 'notEmpty') assert.equal(Object.prototype.hasOwnProperty.call(saved.filter, 'value'), false);
            else assert.deepEqual(saved.filter?.value, { logic: 'and', children: [{ field: item.name, operator: 'contains', value: '支付' }, { field: 'status', operator: 'equals', value: item.status }] });
            const reopened = mapQueryViewDto({ id: 'v', name: item.label, entity: item.entity, scope: 'space', visibility: 'all', createdAt: 1, updatedAt: 1, filter: saved.filter }, { spaceId: 's' }, new Map(), item.frontend);
            const search = buildQueryEntitySearchRequest(item.entity, { config: reopened.config, spaceIds: ['s'], pageSize: 20 }, metadata.fields);
            const groups = buildQueryEntityGroupsRequest(item.entity, { config: reopened.config, spaceIds: ['s'] }, metadata.fields);
            assert.deepEqual(search.warnings, []);
            assert.deepEqual(search.request.filter, saved.filter);
            assert.deepEqual(groups.request.filter, saved.filter);
        }
    }
});

test('merges field options from every source space and deduplicates values', async () => {
    const requests: string[] = [];
    const metadata = await loadQueryEntityMetadata('requirement', ['a', 'b'], {
        fetchSchema: async () => ({ entity: 'requirement', fieldGroups: [{ dataType: 'enum', displayName: '选择', fields: [{
            key: 'project', label: '项目', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, operators: [] },
            valueProvider: { endpoint: '/api/projects?spaceId={spaceId}', optionMapping: { listPath: '$.data.list[*]', valuePath: 'id', displayNamePath: 'name' } },
        }] }] }),
        fetchOptions: async (endpoint) => { requests.push(endpoint); return { data: { list: [{ id: 'shared', name: '公共项目' }, { id: endpoint.endsWith('a') ? 'a' : 'b', name: '项目' }] } }; },
        fetchUsers: async () => ({ list: [], total: 0 }),
    });
    const options = await metadata.loadFieldOptions('project');
    assert.deepEqual(requests.sort(), ['/api/projects?spaceId=a', '/api/projects?spaceId=b']);
    assert.deepEqual(options.map(option => option.value), ['shared', 'a', 'b']);
    await metadata.loadFieldOptions('project');
    assert.equal(requests.length, 2);
});


test('managed view scope follows its own ownership rather than directory or navigation', () => {
    const management = { ...defaultViewSettings(), ownership: 'personal' as const, folderId: 'space-folder' };
    const payload = buildCreateViewPayload({ name: '个人视图', visibility: 'private', management, nav: { pinned: true, scope: 'space' }, config: {}, spaceIds: ['space-a'] }, { currentUserId: 'me', spaceId: 'space-a' }, fields);
    assert.equal(payload.scope, 'personal');
    assert.equal(payload.visibility, 'custom');
    assert.deepEqual(payload.readUserIds, []);
    assert.equal(payload.management?.folderId, 'space-folder');
});


test('personal collaborators retain their member payload and personal ownership', () => {
    const management = { ...defaultViewSettings(), ownership: 'personal' as const, folderId: 'space-folder' };
    const payload = buildCreateViewPayload({ name: '协作视图', visibility: 'specified', management, collaborators: [{ id: 'editor', type: 'user', role: 'editor' }], config: {}, spaceIds: ['space-a'] }, { currentUserId: 'owner', spaceId: 'space-a' }, fields);
    assert.equal(payload.scope, 'personal');
    assert.deepEqual(payload.readUserIds, ['editor']);
    assert.deepEqual(payload.writeUserIds, ['editor']);
    const mapped = mapQueryViewDto({ id: 'personal', name: '协作视图', entity: 'requirement', scope: 'personal', visibility: 'custom', pageSize: 20, created_by: 'owner', writeUsers: [{ id: 'editor', username: '协作者' }], createdAt: '', updatedAt: '' }, { currentUserId: 'owner', spaceId: 'space-a' });
    assert.equal(mapped.visibility, 'specified');
});


test('business-only visibility persists business IDs without requiring static viewers', () => {
    const payload = buildCreateViewPayload({ name: '业务线可见', visibility: 'specified', management: { ...defaultViewSettings(), readBusinessIds: ['business'], folderId: 'folder' }, collaborators: [], config: {}, spaceIds: ['space-a'] }, { spaceId: 'space-a', currentUserId: 'owner' }, fields);
    assert.deepEqual(payload.management?.readBusinessIds, ['business']);
    assert.deepEqual(payload.readUserIds, []);
    assert.deepEqual(payload.readGroupIds, undefined);
});


test('group-only scalar fields remain available without entering the filter picker', () => {
    const fields = mapQuerySchemaToFields({ entity: 'requirement', fieldGroups: [{ dataType: 'text', displayName: '文本', fields: [
        { key: 'actual_proposer', label: '实际提出人', dataType: 'text', capability: { groupable: true, filterable: false, filterUIVisible: true, operators: [] } },
        { key: 'id', label: '内部ID', dataType: 'text', capability: { filterable: true, filterUIVisible: false, operators: [{ operator: 'in' }] } },
    ] }] });
    assert.equal(fields.length, 1);
    assert.equal(fields[0].key, 'actual_proposer');
    assert.equal(fields[0].groupable, true);
    assert.equal(fields[0].groupOnly, true);
    assert.equal(fields[0].type, 'text');
});


test('duplicate column and filter metadata expose one group option using the effective definition', () => {
    const fields = mapQuerySchemaToFields({ entity: 'requirement', fieldGroups: [{ dataType: 'text', displayName: '文本', fields: [
        { key: 'requirement_no', label: '需求编号', dataType: 'text', capability: { groupable: true, filterable: false, filterUIVisible: false, operators: [] } },
        { key: 'requirement_no', label: '需求编号', dataType: 'text', capability: { groupable: true, filterable: true, filterUIVisible: true, operators: [{operator: 'equals'}] } },
    ] }] });
    assert.equal(fields.length, 1);
    assert.equal(fields[0].groupable, true);
    assert.equal(fields[0].groupOnly, undefined);
    assert.deepEqual(fields[0].operators, ['eq']);
});

test.each(['project', 'bug'])('preserves %s combination paths through the management HTTP adapter', async (entity) => {
    const groupKey = entity === 'project' ? 'initiator_business' : 'created_at';
    const fields = mapQuerySchemaToFields({ entity, fieldGroups: [{ dataType: 'enum', displayName: '字段', fields: [
        { key: groupKey, label: groupKey, dataType: entity === 'project' ? 'enum' : 'timestamptz', capability: { filterable: false, groupable: true } },
        { key: 'tags', label: '标签', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, groupable: true, operators: [{ operator: 'equals' }] } },
    ] }] });
    const groupsSpy = vi.spyOn(queryPlatformApi, 'queryGroupsPlatform').mockResolvedValue({ groups: [] });
    const searchSpy = vi.spyOn(queryPlatformApi, 'searchQueryPlatform').mockResolvedValue({ entity, items: [], pagination: { page: 1, pageSize: 20, total: 0, hasMore: false } });
    try {
        const config = { groupBy: [groupKey, 'tags'] };
        await queryEntityGroups(entity, fields, { config, spaceId: 'space', groupMode: 'combination' });
        for (const value of [[], ['a', 'b']]) {
            const groupPath = [{ key: groupKey, value: [entity === 'project' ? 'business' : '2026-11-17T00:00:00Z'] }, { key: 'tags', value }];
            await queryEntityRows({ queryEntity: entity, fields, config, spaceId: 'space', pageSize: 20, cursor: 'next', groupMode: 'combination', groupPath });
            const request = searchSpy.mock.lastCall![0];
            assert.equal(request.groupMode, 'combination');
            assert.deepEqual(request.groupPath, groupPath);
            assert.deepEqual(request.filter, groupsSpy.mock.lastCall![0].filter);
            assert.equal(request.cursor, 'next');
            assert.equal(request.spaceId, 'space');
        }
        assert.equal(groupsSpy.mock.lastCall![0].groupMode, 'combination');
    } finally {
        groupsSpy.mockRestore();
        searchSpy.mockRestore();
    }
});
