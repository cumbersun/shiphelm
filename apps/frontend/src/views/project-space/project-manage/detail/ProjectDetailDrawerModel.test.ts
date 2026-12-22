/**
 * @file src/views/project-space/project-manage/detail/ProjectDetailDrawerModel.test.ts
 * @module project-space/project-manage/detail
 * @description 项目详情状态、Tab、布局与成员归一化模型回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
    attachProjectReturnTo,
    buildProjectDetailNavigationPath,
    buildProjectDetailTabs,
    DEFAULT_PROJECT_DETAIL_TAB,
    formatProjectElapsedDays,
    getProjectDetailDrawerLayoutMeta,
    getProjectDetailStatusMeta,
    buildProjectDeleteConfirm,
    haveSameProjectMemberIds,
    mergeProjectFullscreenParams,
    PROJECT_DETAIL_DRAWER_WIDTH,
    PROJECT_FULLSCREEN_PARAM,
    readProjectFullscreen,
    normalizeProjectMemberGroups,
    safeProjectReturnPath,
    valueOrPending,
} from './ProjectDetailDrawerModel.ts';

test('blocks project deletion until related requirements are unbound manually', () => {
    assert.deepEqual(buildProjectDeleteConfirm({
        projectName: 'Codrive',
        relatedRequirementCount: 2,
        relatedProjectNames: ['关联项目'],
    }), {
        description: '当前项目已关联需求，请先手动解绑后再删除项目。',
        confirmDisabled: true,
    });
    assert.deepEqual(buildProjectDeleteConfirm({
        projectName: 'Codrive',
        relatedRequirementCount: 0,
        relatedProjectNames: ['支付', '账户'],
    }), {
        description: '当前项目已被“支付、账户”关联，是否解除关联并删除项目？',
        confirmDisabled: false,
    });
    assert.deepEqual(buildProjectDeleteConfirm({
        projectName: 'Codrive',
        relatedRequirementCount: 0,
        relatedProjectNames: [],
    }), {
        description: '确认删除“Codrive”？删除后无法恢复。',
        confirmDisabled: false,
    });
});

test('compares project member selections without treating order changes as edits', () => {
    assert.equal(haveSameProjectMemberIds(['u1', 'u2'], ['u1', 'u2']), true);
    assert.equal(haveSameProjectMemberIds(['u1', 'u2'], ['u2', 'u1']), true);
    assert.equal(haveSameProjectMemberIds(['u1'], ['u1', 'u2']), false);
    assert.equal(haveSameProjectMemberIds(['u1', 'u2'], ['u1', 'u3']), false);
});

test('maps project detail status to prototype labels', () => {
    assert.equal(getProjectDetailStatusMeta('in_progress').label, '执行');
    assert.equal(getProjectDetailStatusMeta('DOING').label, '执行');
    assert.equal(getProjectDetailStatusMeta('TODO').label, '待立项');
    assert.equal(getProjectDetailStatusMeta('planning').label, '待立项');
    assert.equal(getProjectDetailStatusMeta('approved').label, '已立项');
    assert.equal(getProjectDetailStatusMeta('pending_approval').label, '待立项');
    assert.equal(getProjectDetailStatusMeta('executing').label, '执行中');
    assert.equal(getProjectDetailStatusMeta('pending_closure', { pending_closure: '待结项' }).label, '待结项');
    assert.equal(getProjectDetailStatusMeta('pending_close', { pending_closure: '待结项' }).label, '待结项');
    assert.equal(getProjectDetailStatusMeta('terminated').label, '已终止');
    assert.equal(getProjectDetailStatusMeta('verifying').label, '验证中');
    assert.equal(getProjectDetailStatusMeta('closed').label, '已结项');
    assert.equal(getProjectDetailStatusMeta('cancelled').label, '已取消');
    assert.equal(getProjectDetailStatusMeta('DONE').label, '完成');
    assert.equal(getProjectDetailStatusMeta('completed').label, '完成');
});

test('formats elapsed days from project timestamps', () => {
    assert.equal(formatProjectElapsedDays({ createdAt: 1_700_000_000 }, 1_700_172_800_000), '已进行 2 天');
    assert.equal(formatProjectElapsedDays({ createdAt: 0, updatedAt: 0 }, 1_700_172_800_000), '');
});

test('builds detail tabs in prototype order with optional counters', () => {
    assert.deepEqual(
        buildProjectDetailTabs({ requirements: 3, comments: 3 }).map((tab) => tab.label),
        ['概览', '甘特图', '动态', '关联项', '成员', '统计'],
    );
    assert.equal(DEFAULT_PROJECT_DETAIL_TAB, 'overview');
});

test('maps detail drawer fullscreen state to drawer layout props', () => {
    assert.deepEqual(getProjectDetailDrawerLayoutMeta(false), {
        width: PROJECT_DETAIL_DRAWER_WIDTH,
        contentClassName: '',
    });
    assert.deepEqual(getProjectDetailDrawerLayoutMeta(true), {
        width: 'calc(100vw - 20px)',
        contentClassName: '',
    });
});

test('uses explicit placeholder for missing project detail fields', () => {
    assert.equal(valueOrPending(''), '待填');
    assert.equal(valueOrPending(undefined, '暂无'), '暂无');
    assert.equal(valueOrPending(' 2026 Q2 '), '2026 Q2');
});

test('normalizes flat and grouped project members by member type', () => {
    const groups = normalizeProjectMemberGroups([
        {
            roleId: 'r-pmo',
            roleKey: 'PMO',
            roleName: 'PMO',
            user: {
                id: 'm1', userId: 'u1', userKey: 'alice', username: 'Alice',
                isPrimary: false, joinedAt: 1, memberType: 'OWNER',
            },
        },
        {
            roleId: 'r-dev', roleKey: 'DEV', roleName: 'DEV', memberType: 'PARTICIPANT',
            users: [{ id: 'm2', userId: 'u2', userKey: 'bob', username: 'Bob', isPrimary: false, joinedAt: 2 }],
        },
        {
            roleId: 'r-watch', roleKey: 'PM', roleName: 'PM', memberType: 'WATCHER',
            users: [{ id: 'm3', userId: 'u3', userKey: 'casey', username: 'Casey', isPrimary: false, joinedAt: 3 }],
        },
    ]);

    assert.deepEqual(groups.OWNER.map((item) => item.user.username), ['Alice']);
    assert.deepEqual(groups.PARTICIPANT.map((item) => item.user.username), ['Bob']);
    assert.deepEqual(groups.WATCHER.map((item) => item.user.username), ['Casey']);
});

test('builds related project navigation with returnTo back to the source project', () => {
    assert.equal(safeProjectReturnPath('//evil'), '');
    assert.equal(
        buildProjectDetailNavigationPath('project-b', new URLSearchParams('spaceId=s1&returnTo=%2Fold&requirementId=r1')),
        '/project-space/projects/project-b?spaceId=s1',
    );
    const attached = attachProjectReturnTo(
        '/project-space/projects/project-b?spaceId=s1',
        '/project-space/projects/project-a?spaceId=s1',
    );
    const params = new URLSearchParams(attached.split('?')[1]);
    assert.equal(params.get('spaceId'), 's1');
    assert.equal(params.get('returnTo'), '/project-space/projects/project-a?spaceId=s1');
});

test('scopes the project fullscreen flag with a project prefix', () => {
    assert.equal(PROJECT_FULLSCREEN_PARAM, 'projectFullscreen');
    assert.equal(readProjectFullscreen(new URLSearchParams('projectFullscreen=1')), true);
    assert.equal(readProjectFullscreen(new URLSearchParams('requirementFullscreen=1')), false);
    assert.equal(
        mergeProjectFullscreenParams(new URLSearchParams('spaceId=s1'), true).toString(),
        'spaceId=s1&projectFullscreen=1',
    );
    assert.equal(
        mergeProjectFullscreenParams(new URLSearchParams('spaceId=s1&projectFullscreen=1'), false).toString(),
        'spaceId=s1',
    );
});
