/**
 * @file src/views/project-space/project-manage/projectRoleCatalog.test.ts
 * @module project-space/project-manage
 * @description 项目核心成员固定角色目录回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildProjectCoreMemberRows,
    buildProjectDetailAddableParticipantRoles,
    buildProjectDetailVisibleParticipantRoles,
    getProjectDetailParticipantRoleLabel,
    hasProjectOwnerPmoMember,
    buildProjectManagerParticipantRoles,
    buildProjectManagerAddableRoles,
    isProjectDetailParticipantRoleRemovable,
    toSingleProjectPmoUserIds,
} from './projectRoleCatalog.ts';

test('manager participant rows hide legacy PMO PD DEV QC while retaining other roles', () => {
    assert.deepEqual(buildProjectManagerParticipantRoles(['PMO', 'PD', 'DEV', 'QC', 'OPS', 'UI']), ['OPS', 'UI']);
    assert.deepEqual(buildProjectManagerAddableRoles(['OPS', 'UI']).map((role) => role.value), ['TS', 'SEC', 'GA']);
});

test('requires at least one owner PMO member on the frontend', () => {
    assert.equal(hasProjectOwnerPmoMember([]), false);
    assert.equal(hasProjectOwnerPmoMember(['']), false);
    assert.equal(hasProjectOwnerPmoMember([' u-pmo ']), true);
});

test('keeps only the first valid PMO member for the single-select frontend', () => {
    assert.deepEqual(toSingleProjectPmoUserIds(['', ' u-pmo-1 ', 'u-pmo-2']), ['u-pmo-1']);
    assert.deepEqual(toSingleProjectPmoUserIds([]), []);
});

test('keeps fixed core roles independent from the participant role catalog', () => {
    assert.deepEqual(buildProjectCoreMemberRows(), [
        { key: 'PMO', label: 'PMO', roleKey: 'PMO' },
        { key: 'PDO', label: 'PDO', roleKey: 'PDO' },
        { key: 'TO', label: 'TO', roleKey: 'TO' },
        { key: 'QCO', label: 'QCO', roleKey: 'QCO' },
    ]);
});

test('keeps visible participant roles in catalog order regardless of API order', () => {
    assert.deepEqual(
        buildProjectDetailVisibleParticipantRoles(['UI', 'PM', 'DEV', 'QC']),
        ['PMO', 'DEV', 'QC', 'UI'],
    );
});

test('offers every role missing from the member API through the addable catalog', () => {
    assert.equal(getProjectDetailParticipantRoleLabel('DEV'), 'Dev');
    assert.deepEqual(buildProjectDetailAddableParticipantRoles(['PD', 'UI']), [
        { value: 'PMO', label: 'PMO' },
        { value: 'DEV', label: 'Dev' },
        { value: 'QC', label: 'QC' },
        { value: 'OPS', label: 'OPS' },
        { value: 'TS', label: 'TS' },
        { value: 'SEC', label: 'SEC' },
        { value: 'GA', label: 'GA' },
    ]);
    assert.equal(isProjectDetailParticipantRoleRemovable('PMO'), false);
    assert.equal(isProjectDetailParticipantRoleRemovable('PM'), false);
    assert.equal(isProjectDetailParticipantRoleRemovable('PD'), true);
    assert.equal(isProjectDetailParticipantRoleRemovable('OPS'), true);
});
