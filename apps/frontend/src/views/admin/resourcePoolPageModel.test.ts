import assert from 'node:assert/strict';
import test from 'node:test';
import type {
    ResourcePoolBusinessRef,
    ResourcePoolModuleOption,
    ResourcePoolPeopleResponse,
    ResourcePoolPerson,
} from '@/api/resourcePoolApi';
import {
    buildResourcePoolBusinessCascaderOptions,
    buildResourcePoolModulePickerOptions,
    buildResourcePoolRows,
    filterCollapsedResourcePoolRows,
    getCollapsedResourcePoolGroupKeys,
    retainResourcePoolBusinessIdsHiddenFromOptions,
    toggleResourcePoolGroupExpansion,
} from './resourcePoolPageModel';

function person(userId: string): ResourcePoolPerson {
    return {
        userId,
        userKey: `account-${userId}`,
        name: `Person ${userId}`,
        businesses: [],
        isOwner: false,
        version: 1,
    };
}

test('groups module options by selected business line when a person has multiple business lines', () => {
    const businesses: ResourcePoolBusinessRef[] = [
        { id: 'business-a', name: '业务线 A', isOwner: false },
        { id: 'business-b', name: '业务线 B', isOwner: false },
    ];
    const modules: ResourcePoolModuleOption[] = [
        { id: 'module-a', name: '通用模块', businessId: 'business-a', status: 'active' },
        { id: 'module-b', name: '通用模块', businessId: 'business-b', status: 'active' },
        { id: 'module-c', name: '其他模块', businessId: 'business-c', status: 'active' },
    ];

    assert.deepEqual(buildResourcePoolModulePickerOptions(modules, businesses), [
        { value: 'module-a', label: '通用模块', description: '业务线 A / 通用模块', group: '业务线 A' },
        { value: 'module-b', label: '通用模块', description: '业务线 B / 通用模块', group: '业务线 B' },
    ]);
});

test('keeps a single-business module picker flat and filters unrelated modules', () => {
    const businesses: ResourcePoolBusinessRef[] = [{ id: 'business-a', name: '业务线 A', isOwner: false }];
    const modules: ResourcePoolModuleOption[] = [
        { id: 'module-a', name: '模块 A', businessId: 'business-a', status: 'active' },
        { id: 'module-b', name: '模块 B', businessId: 'business-b', status: 'active' },
    ];

    assert.deepEqual(buildResourcePoolModulePickerOptions(modules, businesses), [
        { value: 'module-a', label: '模块 A', description: '业务线 A / 模块 A' },
    ]);
});

test('ungrouped resource pool renders one row per local account', () => {
    const response: ResourcePoolPeopleResponse = { list: [person('user-1'), person('user-2'), person('user-1')] };

    const rows = buildResourcePoolRows(response, []);

    assert.deepEqual(rows.map((row) => row.kind === 'person' && row.person.userId), ['user-1', 'user-2']);
    assert.equal(new Set(rows.map((row) => row.key)).size, rows.length);
});

test('grouped resource pool keeps the same person in distinct groups with unique row ids', () => {
    const shared = person('user-1');
    const response: ResourcePoolPeopleResponse = {
        list: [shared],
        groups: [
            { key: 'business-a', name: 'Business A', people: [shared, shared] },
            { key: 'business-b', name: 'Business B', people: [shared] },
        ],
    };

    const rows = buildResourcePoolRows(response, ['business']);
    const personRows = rows.filter((row) => row.kind === 'person');

    assert.equal(personRows.length, 2);
    assert.equal(new Set(rows.map((row) => row.key)).size, rows.length);
});

test('unassigned business group stays last while assigned groups keep their order', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [
            { key: 'business-b', name: 'Business B' },
            { key: 'business-none', name: '无业务线' },
            { key: 'business-a', name: 'Business A' },
        ],
    };

    const rows = buildResourcePoolRows(response, ['business']);
    const rootGroupNames = rows.flatMap((row) => row.kind === 'group' && row.level === 0 ? [row.name] : []);

    assert.deepEqual(rootGroupNames, ['Business B', 'Business A', '无业务线']);
});

test('unassigned business group stays last inside nested role groups', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [{
            key: 'role-qc',
            name: 'QC',
            children: [
                { key: 'business-none', name: '无业务线' },
                { key: 'business-b', name: 'Business B' },
                { key: 'business-a', name: 'Business A' },
            ],
        }],
    };

    const rows = buildResourcePoolRows(response, ['role', 'business']);
    const businessGroupNames = rows.flatMap((row) => row.kind === 'group' && row.level === 1 ? [row.name] : []);

    assert.deepEqual(businessGroupNames, ['Business B', 'Business A', '无业务线']);
});

test('unassigned role group stays last when role is the first grouping dimension', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [
            { key: '', name: '无角色' },
            { key: 'PD', name: 'PD' },
            { key: 'FE', name: 'FE' },
        ],
    };

    const rows = buildResourcePoolRows(response, ['role']);
    const rootGroupNames = rows.flatMap((row) => row.kind === 'group' && row.level === 0 ? [row.name] : []);

    assert.deepEqual(rootGroupNames, ['PD', 'FE', '无角色']);
});

test('unassigned role group stays last inside business groups', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [{
            key: 'business-a',
            name: 'Business A',
            children: [
                { key: '', name: '无角色' },
                { key: 'FE', name: 'FE' },
                { key: 'PD', name: 'PD' },
            ],
        }],
    };

    const rows = buildResourcePoolRows(response, ['business', 'role']);
    const roleGroupNames = rows.flatMap((row) => row.kind === 'group' && row.level === 1 ? [row.name] : []);

    assert.deepEqual(roleGroupNames, ['FE', 'PD', '无角色']);
});

test('group rows count people in the group and nested groups', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [{
            key: 'business-a',
            name: 'Business A',
            people: [person('user-1')],
            children: [{ key: 'role-qc', name: 'QC', people: [person('user-2'), person('user-3')] }],
        }],
    };

    const rows = buildResourcePoolRows(response, ['business', 'role']);
    const business = rows.find((row) => row.kind === 'group' && row.level === 0);

    assert.ok(business?.kind === 'group');
    assert.equal(business.count, 3);
});

test('collapsing a group hides its nested groups and people only', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [
            {
                key: 'business-a',
                name: 'Business A',
                people: [person('user-1')],
                children: [{ key: 'role-qc', name: 'QC', people: [person('user-2')] }],
            },
            { key: 'business-b', name: 'Business B', people: [person('user-3')] },
        ],
    };

    const rows = buildResourcePoolRows(response, ['business', 'role'], new Set(['group:["business-a"]']));
    const collapsedBusiness = rows.find((row) => row.kind === 'group' && row.name === 'Business A');

    assert.deepEqual(rows.map((row) => row.kind === 'group' ? row.name : row.person.userId), [
        'Business A',
        'Business B',
        'user-3',
    ]);
    assert.ok(collapsedBusiness?.kind === 'group');
    assert.equal(collapsedBusiness.count, 2);
    assert.equal(collapsedBusiness.collapsible, true);
});

test('collapsed visibility reuses the prebuilt group rows', () => {
    const response: ResourcePoolPeopleResponse = {
        list: [],
        groups: [{ key: 'business-a', name: 'Business A', people: [person('user-1'), person('user-2')] }],
    };
    const allRows = buildResourcePoolRows(response, ['business']);
    const visibleRows = filterCollapsedResourcePoolRows(allRows, new Set(['group:["business-a"]']));

    assert.equal(visibleRows[0], allRows[0]);
    assert.equal(visibleRows[0]?.kind, 'group');
    assert.equal(visibleRows.length, 1);
});

test('resource pool groups start collapsed until explicitly expanded', () => {
    const rows = buildResourcePoolRows({
        list: [],
        groups: [{
            key: 'business-a',
            name: 'Business A',
            children: [{ key: 'FE', name: 'FE', people: [person('user-1')] }],
        }],
    }, ['business', 'role']);
    const collapsedGroupKeys = getCollapsedResourcePoolGroupKeys(rows, new Set());
    const visibleRows = filterCollapsedResourcePoolRows(rows, collapsedGroupKeys);

    assert.deepEqual(visibleRows.map((row) => row.kind === 'group' ? row.name : row.person.userId), ['Business A']);
    assert.equal(collapsedGroupKeys.size, 2);
});

test('resource pool group expansion is exclusive among siblings and clears collapsed descendants', () => {
    const rows = buildResourcePoolRows({
        list: [],
        groups: [
            {
                key: 'business-a',
                name: 'Business A',
                children: [
                    { key: 'FE', name: 'FE', people: [person('user-1')] },
                    { key: 'PD', name: 'PD', people: [person('user-2')] },
                ],
            },
            { key: 'business-b', name: 'Business B', children: [{ key: 'FE', name: 'FE', people: [person('user-3')] }] },
        ],
    }, ['business', 'role']);
    const groupKey = (name: string) => {
        const group = rows.find((row) => row.kind === 'group' && row.name === name);
        assert.ok(group?.kind === 'group');
        return group.key;
    };
    const businessA = groupKey('Business A');
    const businessB = groupKey('Business B');
    const roleFEA = groupKey('FE');
    const rolePDA = groupKey('PD');

    let expanded = toggleResourcePoolGroupExpansion(rows, new Set(), businessA);
    expanded = toggleResourcePoolGroupExpansion(rows, expanded, roleFEA);
    assert.deepEqual([...expanded].sort(), [businessA, roleFEA].sort());

    expanded = toggleResourcePoolGroupExpansion(rows, expanded, rolePDA);
    assert.deepEqual([...expanded].sort(), [businessA, rolePDA].sort());

    expanded = toggleResourcePoolGroupExpansion(rows, expanded, businessB);
    assert.deepEqual([...expanded], [businessB]);

    expanded = toggleResourcePoolGroupExpansion(rows, expanded, businessB);
    assert.deepEqual([...expanded], []);
});

test('groups business options under their space and keeps unbound businesses top level', () => {
    const options = buildResourcePoolBusinessCascaderOptions([
        { id: 'root-a', name: 'Root A', spaceId: 'space-1', spaceName: '空间一' },
        { id: 'child-a', name: 'Child A', parentId: 'root-a', spaceId: 'space-1', spaceName: '空间一' },
        { id: 'root-b', name: 'Root B', spaceId: 'space-2', spaceName: '空间二' },
        { id: 'orphan', name: 'Orphan' },
    ]);

    assert.deepEqual(options, [
        {
            value: 'space:space-1',
            label: '空间一',
            nonSelectable: true,
            children: [{ value: 'root-a', label: 'Root A', children: [{ value: 'child-a', label: 'Child A' }] }],
        },
        {
            value: 'space:space-2',
            label: '空间二',
            nonSelectable: true,
            children: [{ value: 'root-b', label: 'Root B', children: [] }],
        },
        { value: 'orphan', label: 'Orphan', children: [] },
    ]);
});

test('module picker labels modules with the space and parent business path', () => {
    const businesses: ResourcePoolBusinessRef[] = [{ id: 'business-a', name: '业务线 A', parentId: 'root-a', topLevelName: 'Root A', isOwner: false }];
    const modules: ResourcePoolModuleOption[] = [
        { id: 'module-a', name: '通用模块', businessId: 'business-a', status: 'active' },
        { id: 'module-b', name: '其他模块', businessId: 'business-b', status: 'active' },
    ];

    assert.deepEqual(
        buildResourcePoolModulePickerOptions(modules, businesses, [
            { id: 'root-a', name: 'Root A', spaceId: 'space-1', spaceName: '空间一' },
            { id: 'business-a', name: '业务线 A', parentId: 'root-a', spaceId: 'space-1', spaceName: '空间一' },
        ]),
        [{
            value: 'module-a',
            label: '通用模块',
            description: '空间一 / Root A / 业务线 A / 通用模块',
            group: '空间一 / Root A / 业务线 A',
        }],
    );
});

test('keeps business lines that are no longer offered when saving the editor', () => {
    const options = [{
        value: 'space:real',
        label: '正式空间',
        nonSelectable: true,
        children: [{ value: 'visible', label: '现货' }],
    }];
    assert.deepEqual(
        retainResourcePoolBusinessIdsHiddenFromOptions(['visible'], options, ['visible', 'test-space-line']),
        ['visible', 'test-space-line'],
    );
    assert.deepEqual(
        retainResourcePoolBusinessIdsHiddenFromOptions([], options, ['test-space-line']),
        ['test-space-line'],
    );
});
