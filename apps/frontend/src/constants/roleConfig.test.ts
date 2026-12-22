import assert from 'node:assert/strict';
import test from 'node:test';
import {
    INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES,
    INITIAL_REQUIREMENT_PARTICIPANT_ROLES,
    REQUIREMENT_PARTICIPANT_ROLE_KEYS,
    findMissingRequiredRequirementParticipantRole,
    getParticipantRoleIdentity,
    getRequirementParticipantRoles,
    getRequirementParticipantRoleLabel,
    isRequirementParticipantRoleRemovable,
    isLegacyPmRoleKey,
    isRegularRequirementTemplate,
} from './roleConfig.js';

const legacyDevRoleKeys = ['BE', 'WBE', 'FE', 'APP', 'Engine', 'WS', 'Admin', 'API', 'BI', 'DBA'];

test('requirement participant role options expose DEV instead of legacy technical roles', () => {
    const roleKeys = REQUIREMENT_PARTICIPANT_ROLE_KEYS as readonly string[];

    assert.equal(roleKeys.includes('DEV'), true);
    for (const role of legacyDevRoleKeys) {
        assert.equal(roleKeys.includes(role), false, `${role} should be covered by DEV`);
    }
});

test('default requirement participant roles contain a single DEV slot', () => {
    const roles = getRequirementParticipantRoles().map((item) => item.role);
    const initialRoles = INITIAL_REQUIREMENT_PARTICIPANT_ROLES.map((item) => item.role);

    assert.deepEqual(roles, ['PMO', 'PD', 'DEV', 'QC', 'UI', 'OPS', 'TS']);
    assert.deepEqual(initialRoles, roles);
    assert.equal(roles.filter((role) => role === 'DEV').length, 1);
});

test('new requirement forms do not preselect UI while keeping it available as a role', () => {
    const createRoles = INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES.map((item) => item.role);
    const requirementRoles = INITIAL_REQUIREMENT_PARTICIPANT_ROLES.map((item) => item.role);

    assert.deepEqual(createRoles, ['PMO', 'PD', 'DEV', 'QC']);
    assert.equal(requirementRoles.includes('UI'), true);
});

test('PD remains required and PMO is optional without a regular template', () => {
    const defaultRoles = getRequirementParticipantRoles();
    const pmo = defaultRoles.find((item) => item.role === 'PMO');
    const pd = defaultRoles.find((item) => item.role === 'PD');
    const technicalRequirementPd = getRequirementParticipantRoles(false).find((item) => item.role === 'PD');

    assert.equal(pmo?.required, false);
    assert.equal(pd?.required, true);
    assert.equal(technicalRequirementPd?.required, true);
});

test('requires at least one PD participant', () => {
    assert.equal(findMissingRequiredRequirementParticipantRole({ PD: [] }), 'PD');
    assert.equal(findMissingRequiredRequirementParticipantRole({ PMO: ['pmo-user'] }), 'PD');
    assert.equal(findMissingRequiredRequirementParticipantRole({ PD: ['pd-user'] }), undefined);
});

test('new requirement forms keep required roles while allowing optional roles to be removed', () => {
    const roles = getRequirementParticipantRoles();
    const pd = roles.find((item) => item.role === 'PD');
    const pmo = roles.find((item) => item.role === 'PMO');

    assert.equal(pd && isRequirementParticipantRoleRemovable(pd), false);
    assert.equal(pmo && isRequirementParticipantRoleRemovable(pmo), true);
    assert.equal(isRequirementParticipantRoleRemovable('PD'), false);
    assert.equal(isRequirementParticipantRoleRemovable('PMO'), true);
});

test('labels the unified requirement development role as Dev', () => {
    assert.equal(getRequirementParticipantRoleLabel('DEV'), 'Dev');
});

test('treats legacy PM and PMO as the same participant role', () => {
    assert.equal(getParticipantRoleIdentity('PM'), 'PMO');
    assert.equal(getParticipantRoleIdentity('pmo'), 'PMO');
    assert.equal(isLegacyPmRoleKey('PM'), true);
    assert.equal(isLegacyPmRoleKey('PMO'), false);
});

 test('regular requirements require PMO, accept multiple people and preserve optional types', () => {
    assert.equal(findMissingRequiredRequirementParticipantRole({ PD: ['pd'] }, true), 'PMO');
    for (const PMO of [['one'], ['one', 'two']]) {
        assert.equal(findMissingRequiredRequirementParticipantRole({ PD: ['pd'], PMO }, true), undefined);
    }
    assert.equal(findMissingRequiredRequirementParticipantRole({ PD: ['pd'] }, false), undefined);
    assert.equal(getRequirementParticipantRoles(false).find(role => role.role === 'PMO')?.required, false);
    assert.equal(isRequirementParticipantRoleRemovable('PMO', true), false);
    assert.equal(isRequirementParticipantRoleRemovable({ role: 'PMO', required: true }), false);
    assert.equal(findMissingRequiredRequirementParticipantRole({ PD: ['pd'], PM: ['legacy'] }, true), undefined);
});

test('regular template identity uses backend IDs instead of labels or keys', () => {
    assert.equal(isRegularRequirementTemplate('legacy-env-id', 'legacy-env-id'), true);
    assert.equal(isRegularRequirementTemplate('new-env-id', 'new-env-id'), true);
    assert.equal(isRegularRequirementTemplate('default', 'configured'), false);
    assert.equal(isRegularRequirementTemplate('常规需求', 'configured'), false);
    assert.equal(isRegularRequirementTemplate('', ''), false);
    assert.equal(isRegularRequirementTemplate('some-id', undefined), false);
});
