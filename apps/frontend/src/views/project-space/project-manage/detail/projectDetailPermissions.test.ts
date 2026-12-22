/**
 * @file src/views/project-space/project-manage/detail/projectDetailPermissions.test.ts
 * @module project-space/project-manage/detail
 * @description 项目详情编辑权限回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import type { Project } from '@/api/requirementApi';
import {
    canDeleteProject,
    canEditProjectDetailFields,
    canEditProjectParticipantMembers,
    canManageProjectAsPmoOrAdmin,
    canManageProjectParticipantRoles,
    isProjectPmoUser,
    isSystemAdminUser,
} from './projectDetailPermissions.ts';

const ownerPmoProject = {
    members: [{
        roleKey: 'PMO',
        roleName: 'PMO',
        memberType: 'OWNER',
        users: [{ userId: 'u-pmo' }],
    }],
} as Pick<Project, 'members'>;

const participantPmoProject = {
    members: [{
        roleKey: 'PMO',
        roleName: 'PMO',
        memberType: 'PARTICIPANT',
        users: [{ userId: 'u-participant-pmo' }],
    }],
} as Pick<Project, 'members'>;

const pdoProject = {
    members: [{
        roleKey: 'PDO',
        roleName: 'PDO',
        memberType: 'OWNER',
        users: [{ userId: 'u-pdo' }],
    }],
} as Pick<Project, 'members'>;

test('shows project delete only when is_super_admin is true', () => {
    assert.equal(canDeleteProject({ is_super_admin: true }), true);
    assert.equal(canDeleteProject({ userId: 'u-space', admin_space_ids: ['space-1'] }), false);
    assert.equal(canDeleteProject({ roles: ['ADMIN'], admin_space_ids: ['space-1'] }), false);
    assert.equal(canDeleteProject({ is_super_admin: false, roles: ['SYSTEM_ADMIN'] }), false);
    assert.equal(canDeleteProject({ roles: ['SUPER_ADMIN'] }), false);
    assert.equal(canDeleteProject({ userId: 'u-pmo' }), false);
    assert.equal(canDeleteProject(null), false);
});

test('grants full management to owner PMO and system admin only', () => {
    assert.equal(isSystemAdminUser({ is_super_admin: true }), true);
    assert.equal(isSystemAdminUser({ roles: ['SYSTEM_ADMIN'] }), true);
    assert.equal(isSystemAdminUser({ roles: ['super_admin'] }), true);
    assert.equal(isSystemAdminUser({ roles: ['ADMIN'] }), false);
    assert.equal(isSystemAdminUser({ userId: 'u1', roles: ['DEV'] }), false);
    assert.equal(isProjectPmoUser(ownerPmoProject, 'u-pmo'), true);
    assert.equal(isProjectPmoUser(participantPmoProject, 'u-participant-pmo'), false);
    assert.equal(canManageProjectAsPmoOrAdmin(ownerPmoProject, { userId: 'u-pmo' }), true);
    assert.equal(canManageProjectAsPmoOrAdmin(participantPmoProject, { userId: 'u-participant-pmo' }), false);
    assert.equal(canManageProjectAsPmoOrAdmin(ownerPmoProject, { userId: 'u-admin', is_super_admin: true }), true);
    assert.equal(canEditProjectDetailFields(ownerPmoProject, { userId: 'u-pmo' }), true);
    assert.equal(canEditProjectDetailFields(pdoProject, { userId: 'u-pdo' }), false);
});

test('reads owner member type from nested user when role group omits memberType', () => {
    const legacyOwnerPmoProject = {
        members: [{
            roleKey: 'PMO',
            roleName: 'PMO',
            user: { userId: 'u-legacy-pmo', memberType: 'OWNER' },
        }],
    } as Pick<Project, 'members'>;
    assert.equal(isProjectPmoUser(legacyOwnerPmoProject, 'u-legacy-pmo'), true);
    assert.equal(canManageProjectAsPmoOrAdmin(legacyOwnerPmoProject, { userId: 'u-legacy-pmo' }), true);
});

test('allows owner PDO to edit participant members but not roles or detail fields', () => {
    assert.equal(canEditProjectParticipantMembers(pdoProject, { userId: 'u-pdo' }), true);
    assert.equal(canManageProjectParticipantRoles(pdoProject, { userId: 'u-pdo' }), false);
    assert.equal(canEditProjectParticipantMembers(pdoProject, { userId: 'u-other' }), false);
});
