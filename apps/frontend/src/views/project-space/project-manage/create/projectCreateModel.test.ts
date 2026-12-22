/**
 * @file src/views/project-space/project-manage/create/projectCreateModel.test.ts
 * @module project-space/project-manage
 * @description 新建项目 V5 表单字段白名单与创建请求映射测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import dayjs from 'dayjs';
import {
    buildProjectCreatePayload,
    canSubmitProjectCreate,
    formatProjectCreateApprovalDate,
    PROJECT_CREATE_DEFAULT_LEVEL,
    PROJECT_CREATE_DEFAULT_STATUS,
    PROJECT_CREATE_DEFAULT_TYPE,
    PROJECT_CREATE_FIELD_NAMES,
    PROJECT_DESCRIPTION_TEMPLATE,
} from './projectCreateModel.ts';

test('formats create-drawer approval date for Dayjs and plain Date values', () => {
    assert.equal(formatProjectCreateApprovalDate(undefined), '待填');
    assert.equal(formatProjectCreateApprovalDate(null), '待填');
    assert.equal(formatProjectCreateApprovalDate(dayjs('2025-09-09')), '2025-09-09');
    assert.equal(formatProjectCreateApprovalDate(dayjs(new Date(2025, 8, 9))), '2025-09-09');
});

test('keeps only fields shown in the Figma create-project drawer', () => {
    assert.deepEqual(PROJECT_CREATE_FIELD_NAMES, [
        'name',
        'description',
        'status',
        'projectType',
        'projectLevel',
        'tags',
        'attachments',
        'coreParticipants',
        'approvalDate',
        'milestone',
        'leadBusinessId',
        'collaborationBusinessIds',
        'relatedProjectIds',
    ]);
});

test('provides default type and level for create drawer', () => {
    assert.equal(PROJECT_CREATE_DEFAULT_TYPE, 'improvement');
    assert.equal(PROJECT_CREATE_DEFAULT_LEVEL, 'A');
});

test('provides one rich-text template containing background and goal sections', () => {
    assert.match(PROJECT_DESCRIPTION_TEMPLATE, /<strong>背景<\/strong>/);
    assert.match(PROJECT_DESCRIPTION_TEMPLATE, /<strong>目标<\/strong>/);
});

test('requires project name, type, level and owner PMO before creation; lead business is optional', () => {
    const base = {
        name: 'Codrive',
        projectType: 'construction',
        projectLevel: 'S',
        coreParticipants: { PMO: ['u-pmo'] },
    };
    assert.equal(canSubmitProjectCreate({ ...base, name: '' }), false);
    assert.equal(canSubmitProjectCreate({ ...base, projectType: '' }), false);
    assert.equal(canSubmitProjectCreate({ ...base, projectLevel: '' }), false);
    assert.equal(canSubmitProjectCreate({ ...base, coreParticipants: { PMO: [] } }), false);
    assert.equal(canSubmitProjectCreate(base), true);
    assert.equal(canSubmitProjectCreate({
        name: ' Codrive ',
        projectType: 'construction',
        projectLevel: 'S',
        coreParticipants: { PMO: ['u-pmo'] },
    }), true);
});

test('maps supported fields including schedule and ownership without restoring removed legacy fields', () => {
    const approvalDate = dayjs.unix(1_757_376_000);
    const payload = buildProjectCreatePayload({
        name: ' Codrive ',
        description: ' <p><strong>背景</strong></p><p>现状</p><p><strong>目标</strong></p><p>结果</p> ',
        status: 'executing',
        projectType: 'construction',
        projectLevel: 'S',
        tags: ['前端'],
        attachments: [{ id: 'local-file' }],
        approvalDate,
        milestone: ' Q3 上线 ',
        leadBusinessId: ' biz-lead ',
        collaborationBusinessIds: ['biz-collab', ''],
        relatedProjectIds: ['proj-1', ''],
        coreParticipants: {
            PMO: ['u-pmo', 'u-pmo-history'],
            PDO: ['u-pdo'],
            TO: [],
            QCO: ['u-qco', 'u-qco-app'],
        },
    }, 'space-1');

    assert.deepEqual(payload, {
        name: 'Codrive',
        description: '<p><strong>背景</strong></p><p>现状</p><p><strong>目标</strong></p><p>结果</p>',
        status: PROJECT_CREATE_DEFAULT_STATUS,
        projectType: 'construction',
        projectLevel: 'S',
        tags: ['前端'],
        spaceId: 'space-1',
        members: [
            { roleKey: 'PMO', memberType: 'OWNER', users: ['u-pmo'] },
            { roleKey: 'PDO', memberType: 'OWNER', users: ['u-pdo'] },
            { roleKey: 'QCO', memberType: 'OWNER', users: ['u-qco', 'u-qco-app'] },
        ],
        ownerUserId: ['u-pmo'],
        leadBusinessId: 'biz-lead',
        businessIds: ['biz-collab'],
        relatedProjectIds: ['proj-1'],
        milestone: 'Q3 上线',
        approvalDate: 1_757_376_000,
    });
    assert.equal('background' in payload, false);
    assert.equal('businessGoal' in payload, false);
    assert.equal('includeScope' in payload, false);
    assert.deepEqual(payload.tags, ['前端']);
    assert.equal('attachments' in payload, false);
});

test('omits optional schedule and ownership fields when empty', () => {
    const payload = buildProjectCreatePayload({
        name: 'Codrive',
        projectType: PROJECT_CREATE_DEFAULT_TYPE,
        projectLevel: PROJECT_CREATE_DEFAULT_LEVEL,
        leadBusinessId: 'biz-lead',
        coreParticipants: { PMO: ['u-pmo'] },
        collaborationBusinessIds: [],
        relatedProjectIds: [],
        milestone: '   ',
    }, 'space-1');

    assert.equal(payload.leadBusinessId, 'biz-lead');
    assert.equal('businessIds' in payload, false);
    assert.equal('relatedProjectIds' in payload, false);
    assert.equal('milestone' in payload, false);
    assert.equal('approvalDate' in payload, false);
});
