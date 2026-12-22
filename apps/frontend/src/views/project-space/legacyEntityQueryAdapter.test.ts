/**
 * @file src/views/project-space/legacyEntityQueryAdapter.test.ts
 * @module project-space
 * @description 查询平台项目与缺陷行数据适配测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import type { EntityFieldDef, EntityViewConfig } from '@/components/advanced-entity/advancedEntityTypes';
import {
    buildBugWorkspaceEntityConfig,
    mapQueryBugRow,
    mapQueryProjectRow,
    withEntitySortFallback,
} from './legacyEntityQueryAdapter.ts';

const fields: EntityFieldDef[] = [
    { key: 'title', label: '标题', type: 'text', operators: ['contains', 'eq'] },
    { key: 'project', label: '项目', type: 'relation', operators: ['eq'], options: [{ value: 'p1', label: '项目一' }] },
    { key: 'status', label: '状态', type: 'enum', operators: ['eq', 'notIn'] },
    { key: 'severity', label: '严重度', type: 'enum', operators: ['eq', 'in'] },
    { key: 'updated_at', label: '更新时间', type: 'date', operators: ['gte'], sortable: true },
];

test('merges saved filters with existing bug quick filters without changing the base config', () => {
    const base: EntityViewConfig = {
        filter: {
            type: 'group',
            logic: 'and',
            children: [{ type: 'condition', field: 'title', op: 'contains', value: '登录' }],
        },
    };
    const next = buildBugWorkspaceEntityConfig(base, fields, {
        quick: 'critical',
        advanced: { projectId: 'p1' },
    });

    assert.equal(base.filter?.children.length, 1);
    assert.equal(next.filter?.logic, 'and');
    assert.deepEqual(next.filter?.children[1], {
        type: 'group',
        logic: 'and',
        children: [
            { type: 'condition', field: 'severity', op: 'in', value: ['blocker', 'critical'] },
            { type: 'condition', field: 'project', op: 'eq', value: 'p1' },
        ],
    });
});

test('keeps legacy severity values scalar and lets quick status override advanced status', () => {
    const severityConfig = buildBugWorkspaceEntityConfig({}, fields, {
        quick: 'all',
        advanced: { severity: 'major' },
    });
    assert.deepEqual(severityConfig.filter?.children, [
        { type: 'condition', field: 'severity', op: 'eq', value: 'major' },
    ]);

    const closedConfig = buildBugWorkspaceEntityConfig({}, fields, {
        quick: 'closed',
        advanced: { status: 'handling', noInStatus: 'resolved,closed' },
    });
    assert.deepEqual(closedConfig.filter?.children, [
        { type: 'condition', field: 'status', op: 'eq', value: 'closed' },
    ]);
});

test('adds the old default sort only when a saved view has no sort rule', () => {
    assert.deepEqual(withEntitySortFallback({}, fields, ['updatedAt'], 'desc').sort, [
        { field: 'updated_at', order: 'desc' },
    ]);
    const configured = { sort: [{ field: 'severity', order: 'asc' as const }] };
    assert.equal(withEntitySortFallback(configured, fields, ['updatedAt'], 'desc'), configured);
});

test('maps query platform project rows into the existing project list model', () => {
    const project = mapQueryProjectRow({
        id: 'p1',
        project_key: 'PROJ-1',
        name: '查询平台项目',
        status: 'in_progress',
        priority: 'P1',
        project_level: 'A',
        health_status: 'at_risk',
        progress_description: '接口联调中',
        requirement_count: 8,
        related_projects: [{ id: 'p2', projectNo: 'PRJ-2', name: '关联项目', status: 'approved' }],
        tags: [{ id: 'tag-1', name: '重点项目', kind: 'CUSTOM', code: null }],
        owner_user_ids: ['u1'],
        created_at: '2026-07-01T00:00:00Z',
        updated_at: '2026-07-02T00:00:00Z',
    });

    assert.equal(project.id, 'p1');
    assert.equal(project.projectKey, 'PROJ-1');
    assert.deepEqual(project.ownerUserId, ['u1']);
    assert.equal(project.priority, 'P1');
    assert.equal(project.projectLevel, 'A');
    assert.equal(project.healthStatus, 'at_risk');
    assert.equal(project.progressDescription, '接口联调中');
    assert.equal(project.requirementCount, 8);
    assert.equal(project.relatedProjects?.[0]?.id, 'p2');
    assert.equal(project.tags?.[0]?.name, '重点项目');
    assert.ok(project.updatedAt > project.createdAt);
});

test('maps query platform bug rows and resolves project labels from schema options', () => {
    const bug = mapQueryBugRow({
        id: 'b1',
        bug_no: 'BUG-1',
        title: '查询平台 BUG',
        severity: 'critical',
        status: 'handling',
        project_id: 'p1',
        client_type: ['web'],
        created_at: '2026-07-01T00:00:00Z',
        updated_at: '2026-07-02T00:00:00Z',
    }, fields);

    assert.equal(bug.bugNo, 'BUG-1');
    assert.equal(bug.projectName, '项目一');
    assert.equal(bug.severity, 'critical');
    assert.deepEqual(bug.clientType, ['web']);
});

test('maps bug assignees from assigneeUserIds and query dict labels', () => {
    const bug = mapQueryBugRow({
        id: 'b2',
        title: '经办人 BUG',
        assigneeUserIds: ['user-a'],
    }, fields, [{
        key: 'assignee_user',
        label: 'bug经办人',
        jsonPath: '$.assigneeUserIds[*]',
        dictKey: 'assignee_user',
    }], {
        assignee_user: { 'user-a': 'Sally_Z-GROWTH-QC-RDJ' },
    });

    assert.deepEqual(bug.assignees, [{
        userId: 'user-a',
        userName: 'Sally_Z-GROWTH-QC-RDJ',
    }]);
    assert.equal(bug.queryColumnValues.assignee_user, 'Sally_Z-GROWTH-QC-RDJ');
});

test('keeps creator identity, avatar and dictionary labels for optional list columns', () => {
    const columns = [{ key: 'created_by', label: '创建人', jsonPath: '$.createdById', dictKey: 'created_by' }];
    const row = mapQueryBugRow({ id: 'b1', bugNo: 'BUG-1', createdById: 'u1', createdByAvatarUrl: 'avatar.png' }, [], columns, { created_by: { u1: 'Alice、Team' } });
    assert.equal(row.createdById, 'u1');
    assert.equal(row.createdByName, 'Alice、Team');
    assert.equal(row.createdByAvatarUrl, 'avatar.png');
    assert.deepEqual(row.queryPeopleValues.created_by, [{ id: 'u1', name: 'Alice、Team', avatarUrl: 'avatar.png' }]);
});
