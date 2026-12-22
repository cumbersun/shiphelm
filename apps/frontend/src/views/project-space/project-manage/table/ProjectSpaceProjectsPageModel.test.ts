/**
 * @file src/views/project-space/project-manage/table/ProjectSpaceProjectsPageModel.test.ts
 * @module project-space/project-manage
 * @description 项目列表纯函数模型的行为回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
    deriveProjectListStats,
    filterProjectsForView,
    getBackendProjectView,
    getProjectHealthTagPresentation,
    getProjectLevelTagTone,
    getProjectListStatusMeta,
    getProjectStatusTagPresentation,
    getProjectListTableScroll,
    mapProjectSummaryStats,
    PROJECT_COLUMN_DISPLAY_ORDER,
    PROJECT_DEFAULT_VISIBLE_PRESET_KEYS,
    shouldRenderProjectListFooter,
} from './ProjectSpaceProjectsPageModel.ts';

const projects = [
    {
        id: 'p1',
        name: 'PAY ToC',
        status: 'DONE',
        ownerUserId: ['u1'],
        owners: [{ id: 'u1', username: 'Alice' }],
        memberUsernames: ['Bob'],
        businessId: 'pay-toc',
    },
    {
        id: 'p2',
        name: '账户体系',
        status: 'DOING',
        ownerUserId: ['u2'],
        owners: [{ id: 'u2', username: 'Casey' }],
        memberUsernames: ['Alice'],
        businessIds: ['account'],
    },
    {
        id: 'p3',
        name: '收银台改版',
        status: 'TODO',
        ownerUserId: [],
        owners: [],
        memberUsernames: ['Dana'],
    },
];

test('derives project list summary metrics from existing list data', () => {
    assert.deepEqual(deriveProjectListStats(projects, { userId: 'u1', username: 'Alice' }), {
        total: 3,
        done: 1,
        participantTotal: 4,
        mine: 2,
    });
});

test('keeps backend list results unchanged for every project tab', () => {
    assert.deepEqual(
        filterProjectsForView(projects, 'participating', { userId: 'u1', username: 'Alice' }).map((item) => item.id),
        ['p1', 'p2', 'p3'],
    );
    assert.equal(filterProjectsForView(projects, 'created').length, projects.length);
    assert.equal(filterProjectsForView(projects, 'watching').length, projects.length);
});

test('maps supported list views to backend query view values', () => {
    assert.equal(getBackendProjectView('all'), 'all');
    assert.equal(getBackendProjectView('created'), 'created');
    assert.equal(getBackendProjectView('participating'), 'participating');
    assert.equal(getBackendProjectView('watching'), 'watching');
});

test('normalizes upgraded project statuses for list display', () => {
    assert.equal(getProjectListStatusMeta('planning').label, '规划');
    assert.equal(getProjectListStatusMeta('TODO').label, '规划');
    assert.equal(getProjectListStatusMeta('design').label, '规划');
    assert.equal(getProjectListStatusMeta('in_progress').label, '执行');
    assert.equal(getProjectListStatusMeta('DOING').label, '执行');
    assert.equal(getProjectListStatusMeta('completed').label, '完成');
    assert.equal(getProjectListStatusMeta('DONE').label, '完成');
    const statusLabels = {
        pending_approval: '待立项',
        executing: '执行中',
        pending_closure: '待结项',
        terminated: '已终止',
    };
    assert.equal(getProjectListStatusMeta('pending_approval', statusLabels).label, '待立项');
    assert.equal(getProjectListStatusMeta('executing', statusLabels).label, '执行中');
    assert.equal(getProjectListStatusMeta('pending_closure', statusLabels).label, '待结项');
    assert.equal(getProjectListStatusMeta('terminated', statusLabels).label, '已终止');
});

test('maps project list status capsules to the Figma semantic palette', () => {
    assert.deepEqual(getProjectStatusTagPresentation('executing'), { variant: 'status', tone: 'success' });
    assert.deepEqual(getProjectStatusTagPresentation('pending_approval'), { variant: 'status', tone: 'warning' });
    assert.deepEqual(getProjectStatusTagPresentation('approved'), { variant: 'priority', tone: 'p2' });
    assert.deepEqual(getProjectStatusTagPresentation('closed'), { variant: 'priority', tone: 'p2' });
    assert.deepEqual(getProjectStatusTagPresentation('terminated'), { variant: 'status', tone: 'muted' });
    assert.deepEqual(getProjectStatusTagPresentation('unknown-status'), { variant: 'status', tone: 'muted' });
});

test('maps project health and level capsules to the Figma semantic palette', () => {
    assert.deepEqual(getProjectHealthTagPresentation('off_track'), { variant: 'priority', tone: 'p0' });
    assert.deepEqual(getProjectHealthTagPresentation('critical'), { variant: 'priority', tone: 'p0' });
    assert.deepEqual(getProjectHealthTagPresentation('at_risk'), { variant: 'status', tone: 'warning' });
    assert.deepEqual(getProjectHealthTagPresentation('normal'), { variant: 'status', tone: 'success' });
    assert.deepEqual(getProjectHealthTagPresentation(''), { variant: 'status', tone: 'muted' });

    assert.equal(getProjectLevelTagTone('S'), 'p0');
    assert.equal(getProjectLevelTagTone('a'), 'p1');
    assert.equal(getProjectLevelTagTone('B'), 'p2');
    assert.equal(getProjectLevelTagTone('C'), 'p3');
    assert.equal(getProjectLevelTagTone('unknown'), 'p3');
});

test('maps project summary response into list card metrics', () => {
    assert.deepEqual(
        mapProjectSummaryStats({
            totalProjects: 8,
            participantCount: 12,
            completedProjects: 3,
            myParticipatedProjects: 5,
        }),
        [
            { label: '总数', value: 8 },
            { label: '已完成', value: 3 },
            { label: '参与人员总数', value: 12 },
            { label: '我参与的', value: 5 },
        ],
    );
});

test('configures project list table with vertical scroll so long lists remain reachable', () => {
    assert.deepEqual(getProjectListTableScroll(286.8), {
        x: 1640,
        y: 286,
    });
    assert.equal(getProjectListTableScroll(0).y, 1);
});

test('keeps project count in the list header instead of a duplicated bottom footer', () => {
    assert.equal(shouldRenderProjectListFooter(), false);
});

test('defines default visible project list columns in product order', () => {
    assert.deepEqual(PROJECT_DEFAULT_VISIBLE_PRESET_KEYS, [
        'name',
        'projectType',
        'healthStatus',
        'projectLevel',
        'status',
        'leadBusiness',
        'PMO',
        'requirementCount',
        'approvalDate',
    ]);
    assert.deepEqual(PROJECT_COLUMN_DISPLAY_ORDER.slice(0, 9), [...PROJECT_DEFAULT_VISIBLE_PRESET_KEYS]);
});
