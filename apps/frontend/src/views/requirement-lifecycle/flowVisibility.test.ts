import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildRequirementActiveRoleKeys,
    isTranslationFlowCard,
    shouldShowRequirementFlowCard,
} from './flowVisibility.ts';

const roleCatalog = [
    { roleKey: 'RD', category: 'DEV' },
    { roleKey: 'PD', category: 'PD' },
    { roleKey: 'QC', category: 'QC' },
];

test('matches flow cards to requirement roles without merging RD into DEV', () => {
    const activeRoles = buildRequirementActiveRoleKeys({
        members: [
            { roleKey: 'PD', users: [{ userId: 'pd-user' }] },
            { roleKey: 'DEV', users: [{ userId: 'dev-user' }] },
        ],
        participants: {},
    }, roleCatalog);

    assert.equal(
        shouldShowRequirementFlowCard({ series: 'T', roles: [{ roleKey: 'RD' }] }, activeRoles, roleCatalog),
        false,
    );
    assert.equal(
        shouldShowRequirementFlowCard({ series: 'T', roles: [{ roleKey: 'DEV' }] }, activeRoles, roleCatalog),
        true,
    );
    assert.equal(
        shouldShowRequirementFlowCard({ series: 'P', roles: [{ roleKey: 'QC' }] }, activeRoles, roleCatalog),
        false,
    );
    assert.equal(
        shouldShowRequirementFlowCard({ series: 'P' }, activeRoles, roleCatalog),
        false,
    );
});

test('hides the retired translation workflow node from current requirement flows', () => {
    assert.equal(isTranslationFlowCard({ nodeCode: 'TRANSLATION' }), true);
    assert.equal(isTranslationFlowCard({ integrationType: 'transflow' }), true);
    assert.equal(isTranslationFlowCard({ nodeCode: 'DEVELOPMENT' }), false);
});

test('treats newly added draft roles as active before users are selected', () => {
    const activeRoles = buildRequirementActiveRoleKeys({
        members: [],
        participants: {},
        enabledRoleKeys: ['QC'],
    }, roleCatalog);

    assert.equal(
        shouldShowRequirementFlowCard({ roles: [{ roleKey: 'QC' }] }, activeRoles, roleCatalog),
        true,
    );
});

test('does not activate flow cards from watcher role groups', () => {
    const activeRoles = buildRequirementActiveRoleKeys({
        members: [{ roleKey: 'QC', memberType: 'WATCHER', users: [{ userId: 'watcher' }] }],
        participants: {},
    }, roleCatalog);
    assert.equal(activeRoles.has('QC'), false);
});
