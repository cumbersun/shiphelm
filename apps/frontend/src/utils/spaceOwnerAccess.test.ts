import assert from 'node:assert/strict';
import test from 'node:test';
import { getSpaceConfigurationAccess, getSpaceManagementVisibility, isOwnerOfSpace, resolveSpaceManagementTab } from './spaceOwnerAccess.ts';

test('owner access only matches explicitly assigned spaces', () => {
    const user = { owner_space_ids: ['rina03-id'] };

    assert.equal(isOwnerOfSpace(user, 'rina03-id'), true);
    assert.equal(isOwnerOfSpace(user, 'another-space-id'), false);
    assert.equal(isOwnerOfSpace({ owner_space_ids: [] }, 'rina03-id'), false);
    assert.equal(isOwnerOfSpace(undefined, 'rina03-id'), false);
});

test('space configuration access is scoped to the selected space', () => {
    const owner = { is_super_admin: false, owner_space_ids: ['rina03-id'] };

    assert.equal(getSpaceConfigurationAccess(owner, { id: 'rina03-id' }), 'repository');
    assert.equal(getSpaceConfigurationAccess(owner, { id: 'another-space-id' }), 'none');
    assert.equal(getSpaceConfigurationAccess(owner, { id: 'another-space-id', is_space_admin: true }), 'full');
    assert.equal(getSpaceConfigurationAccess({ is_super_admin: true }, { id: 'another-space-id' }), 'full');
});

test('business line configuration is limited to system administrators and repository-only owners', () => {
    const systemAdmin = getSpaceManagementVisibility({ is_super_admin: true, owner_space_ids: ['rina03-id'] }, { id: 'rina03-id', is_space_admin: true });
    const spaceAdmin = getSpaceManagementVisibility({ owner_space_ids: ['rina03-id'] }, { id: 'rina03-id', is_space_admin: true });
    const owner = getSpaceManagementVisibility({ owner_space_ids: ['rina03-id'] }, { id: 'rina03-id' });

    assert.equal(systemAdmin.businessLines, 'full');
    assert.equal(resolveSpaceManagementTab('groups', systemAdmin), 'groups');
    assert.equal(spaceAdmin.businessLines, 'hidden');
    assert.equal(spaceAdmin.groups, true);
    assert.equal(systemAdmin.templates, true);
    assert.equal(spaceAdmin.templates, false);
    assert.equal(resolveSpaceManagementTab('business-lines', spaceAdmin), 'groups');
    assert.equal(resolveSpaceManagementTab('templates', spaceAdmin), 'groups');
    assert.equal(resolveSpaceManagementTab(null, spaceAdmin), 'groups');
    assert.deepEqual(owner, { businessLines: 'repository', groups: false, templates: false });
    assert.equal(resolveSpaceManagementTab('groups', owner), 'business-lines');
    assert.equal(resolveSpaceManagementTab('templates', { businessLines: 'hidden', groups: false, templates: false }), null);
});

test('space administrators only see groups, while system administrators retain template management', () => {
    const spaceAdmin = getSpaceManagementVisibility({ is_super_admin: false }, { id: 'rina03-id', is_space_admin: true });
    assert.deepEqual(spaceAdmin, { businessLines: 'hidden', groups: true, templates: false });
    assert.equal(resolveSpaceManagementTab('templates', spaceAdmin), 'groups');

    const systemAdmin = getSpaceManagementVisibility({ is_super_admin: true }, { id: 'rina03-id' });
    assert.deepEqual(systemAdmin, { businessLines: 'full', groups: true, templates: true });
    assert.equal(resolveSpaceManagementTab('templates', systemAdmin), 'templates');
});
