/**
 * @file src/views/project-space/project-manage/detail/detailFormModel.test.ts
 * @module project-space/project-manage/detail
 * @description 项目详情新契约字段到编辑表单的映射测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildProjectDetailFieldPatch,
    pickChangedProjectPatch,
    projectToDetailFormValues,
} from './detailFormModel.ts';

test('maps project level, health and progress contract fields without using priority as level', () => {
    const values = projectToDetailFormValues({
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        status: 'executing',
        projectType: 'construction',
        projectLevel: 'S',
        priority: 'P2',
        healthStatus: 'at_risk',
        progressDescription: '等待后端联调',
        createdAt: 1,
        updatedAt: 2,
    });

    assert.equal(values.projectType, 'construction');
    assert.equal(values.projectLevel, 'S');
    assert.equal(values.healthStatus, 'at_risk');
    assert.equal(values.progressDescription, '等待后端联调');
    assert.equal('priority' in values, false);
});

test('buildProjectDetailFieldPatch returns null when edited field is unchanged', () => {
    const project = {
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        status: 'pending_approval',
        projectType: 'construction',
        projectLevel: 'S',
        createdAt: 1,
        updatedAt: 2,
    };

    const patch = buildProjectDetailFieldPatch(
        project,
        { status: 'pending_approval', projectType: 'construction' },
        ['status'],
    );

    assert.equal(patch, null);
});

test('buildProjectDetailFieldPatch only includes changed edited fields', () => {
    const project = {
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        status: 'pending_approval',
        projectType: 'construction',
        projectLevel: 'S',
        createdAt: 1,
        updatedAt: 2,
    };

    const patch = buildProjectDetailFieldPatch(
        project,
        { status: 'executing', projectType: 'evolution' },
        ['status'],
    );

    assert.deepEqual(patch, { status: 'executing' });
});

test('approvalDate round-trips through form values and field patch', () => {
    const project = {
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        status: 'pending_approval',
        approvalDate: 1_757_376_000, // 2025-09-09 00:00 UTC（秒）
        createdAt: 1,
        updatedAt: 2,
    };

    // 表单值：秒级时间戳 → Dayjs
    const values = projectToDetailFormValues(project);
    assert.equal(values.approvalDate?.isValid(), true);
    assert.equal(values.approvalDate?.unix(), 1_757_376_000);

    // 没改：不产生 patch
    assert.equal(buildProjectDetailFieldPatch(project, values, ['approvalDate']), null);

    // 改了：只带 approvalDate，且是秒级时间戳
    const changed = { ...values, approvalDate: values.approvalDate!.add(1, 'day') };
    const patch = buildProjectDetailFieldPatch(project, changed, ['approvalDate']);
    assert.deepEqual(patch, { approvalDate: 1_757_376_000 + 86_400 });

    // 清空：显式置 null
    const cleared = buildProjectDetailFieldPatch(project, { ...values, approvalDate: undefined }, ['approvalDate']);
    assert.deepEqual(cleared, { approvalDate: null });
});

test('milestone round-trips through form values and field patch', () => {
    const project = {
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        status: 'pending_approval',
        milestone: '完成核心流程联调',
        createdAt: 1,
        updatedAt: 2,
    };

    const values = projectToDetailFormValues(project);
    assert.equal(values.milestone, '完成核心流程联调');
    assert.equal(buildProjectDetailFieldPatch(project, values, ['milestone']), null);
    assert.deepEqual(
        buildProjectDetailFieldPatch(project, { ...values, milestone: '完成灰度发布' }, ['milestone']),
        { milestone: '完成灰度发布' },
    );
    assert.deepEqual(
        buildProjectDetailFieldPatch(project, { ...values, milestone: '   ' }, ['milestone']),
        { milestone: '' },
    );
});

test('switching status to approved stamps approvalDate with now, other transitions do not', () => {
    const now = 1_760_000_000;
    const base = {
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        approvalDate: 1_700_000_000, // 已有旧值，切到已立项时要被覆盖
        createdAt: 1,
        updatedAt: 2,
    };

    // 待立项 → 已立项：status + approvalDate 一起进 patch，旧值被覆盖
    assert.deepEqual(
        buildProjectDetailFieldPatch({ ...base, status: 'pending_approval' }, { status: 'approved' }, ['status'], now),
        { status: 'approved', approvalDate: now },
    );

    // 已立项 → 已立项（没变）：不出 patch
    assert.equal(
        buildProjectDetailFieldPatch({ ...base, status: 'approved' }, { status: 'approved' }, ['status'], now),
        null,
    );

    // 已立项 → 执行中：只改 status，不动立项时间
    assert.deepEqual(
        buildProjectDetailFieldPatch({ ...base, status: 'approved' }, { status: 'executing' }, ['status'], now),
        { status: 'executing' },
    );
});

test('pickChangedProjectPatch skips unchanged sidebar quick patches', () => {
    const project = {
        id: 'p1',
        projectKey: 'P1',
        name: '项目一',
        status: 'executing',
        healthStatus: 'normal',
        benefitAchievement: 'meet_expectation',
        relatedProjectIds: ['rp-1'],
        createdAt: 1,
        updatedAt: 2,
    };

    assert.equal(pickChangedProjectPatch(project, { healthStatus: 'normal' }), null);
    assert.equal(pickChangedProjectPatch(project, { benefitAchievement: 'meet_expectation' }), null);
    assert.equal(pickChangedProjectPatch(project, { relatedProjectIds: ['rp-1'] }), null);
    assert.deepEqual(
        pickChangedProjectPatch(project, { healthStatus: 'at_risk' }),
        { healthStatus: 'at_risk' },
    );
});

test('pickChangedProjectPatch keeps title and milestone edits', () => {
    const project = { id: 'p1', projectKey: 'P1', name: '项目一', milestone: '一期', status: 'executing', createdAt: 1, updatedAt: 2 };

    assert.deepEqual(pickChangedProjectPatch(project, { milestone: ' 二期 ' }), { milestone: '二期' });
    assert.deepEqual(pickChangedProjectPatch(project, { milestone: '' }), { milestone: '' });
    assert.equal(pickChangedProjectPatch(project, { milestone: '一期 ' }), null);
    assert.deepEqual(pickChangedProjectPatch({ ...project, milestone: undefined }, { milestone: '新里程碑' }), { milestone: '新里程碑' });
    assert.deepEqual(pickChangedProjectPatch(project, { name: '项目二' }), { name: '项目二' });
    assert.equal(pickChangedProjectPatch(project, { name: '  ' }), null);
});
