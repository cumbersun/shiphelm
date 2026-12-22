import assert from 'node:assert/strict';
import test from 'node:test';
import {
    fetchMockRequirementViews,
    queryRequirementRows,
    updateMockRequirementView,
    type RequirementManagementRow,
} from './requirementManagementMockApi.js';
import type { EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes.js';

const rows: RequirementManagementRow[] = [
    {
        id: 'REQ-1',
        title: '合约下单面板重构',
        projectName: '合约专项-Q3',
        status: 'in_progress',
        statusText: '进行中',
        priority: 'P0',
        PM: 'sara-pm',
        PD: 'dora-pm',
        DEV: 'ken-dev',
        QC: 'nina-qc',
        updatedAt: 1761724800000,
        creatorId: 'user-a',
        participantIds: ['user-b'],
        watcherIds: ['user-c'],
        favoriteUserIds: ['user-a'],
    },
    {
        id: 'REQ-2',
        title: '行情 K 线性能优化',
        projectName: '行情专项-SP11',
        status: 'in_progress',
        statusText: '进行中',
        priority: 'P1',
        PM: 'mike-pm',
        PD: 'dora-pm',
        DEV: 'ivy-dev',
        QC: 'nina-qc',
        updatedAt: 1761638400000,
        creatorId: 'user-b',
        participantIds: ['user-a'],
        watcherIds: [],
        favoriteUserIds: [],
    },
    {
        id: 'REQ-3',
        title: '钱包提币风控规则',
        projectName: '风控加固-SP10',
        status: 'completed',
        statusText: '已完成',
        priority: 'P0',
        PM: 'sara-pm',
        PD: 'will-pd',
        DEV: 'ken-dev',
        QC: 'zoe-qc',
        updatedAt: 1761552000000,
        creatorId: 'user-c',
        participantIds: ['user-a', 'user-b'],
        watcherIds: ['user-a'],
        favoriteUserIds: ['user-b'],
    },
];

test('filters requirements by nested and/or conditions', () => {
    const config: EntityViewConfig = {
        filter: {
            type: 'group',
            logic: 'and',
            children: [
                { type: 'condition', field: 'priority', op: 'eq', value: 'P0' },
                {
                    type: 'group',
                    logic: 'or',
                    children: [
                        { type: 'condition', field: 'status', op: 'eq', value: 'in_progress' },
                        { type: 'condition', field: 'projectName', op: 'contains', value: '风控' },
                    ],
                },
            ],
        },
    };

    const result = queryRequirementRows(rows, { config, page: 1, pageSize: 20 });

    assert.deepEqual(result.list.map((row) => row.id), ['REQ-1', 'REQ-3']);
    assert.equal(result.total, 2);
});

test('sorts requirements by updated time desc and paginates', () => {
    const result = queryRequirementRows(rows, {
        config: {
            sort: [{ field: 'updatedAt', order: 'desc' }],
        },
        page: 1,
        pageSize: 2,
    });

    assert.deepEqual(result.list.map((row) => row.id), ['REQ-1', 'REQ-2']);
    assert.equal(result.total, 3);
    assert.equal(result.hasMore, true);
});

test('groups requirements by status after filters are applied', () => {
    const result = queryRequirementRows(rows, {
        config: {
            includeClosed: true,
            filter: {
                type: 'group',
                logic: 'and',
                children: [
                    { type: 'condition', field: 'priority', op: 'in', value: ['P0', 'P1'] },
                ],
            },
            groupBy: ['status'],
        },
        page: 1,
        pageSize: 20,
    });

    assert.deepEqual(result.groups, [
        { key: 'status', value: 'in_progress', count: 2 },
        { key: 'status', value: 'completed', count: 1 },
    ]);
});

test('marks only views owned by the current user as editable', async () => {
    const views = await fetchMockRequirementViews({
        spaceId: 'space-a',
        currentUserId: 'user-a',
        currentUserName: 'sara-pm',
    });
    const ownedView = views.find((view) => view.id === 'mock-view-sprint');
    const otherView = views.find((view) => view.id === 'mock-view-cross-business');

    assert.equal(ownedView?.permissions?.canChangeVisibility, true);
    assert.equal(otherView?.permissions?.canChangeVisibility, false);
});

test('rejects visibility changes made by someone other than the view owner', async () => {
    await assert.rejects(
        updateMockRequirementView(
            'mock-view-cross-business',
            { visibility: 'private' },
            { spaceId: 'space-a', currentUserId: 'user-a', currentUserName: 'sara-pm' },
        ),
        /仅视图所有人可以修改该视图/,
    );
});
