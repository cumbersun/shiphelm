import assert from 'node:assert/strict';
import test from 'node:test';
import { matchLifecycleUserByIdentity, normalizeNexusUserEmail } from './ProjectSpaceKnowledgeBasesPage.validation';

test('normalizeNexusUserEmail appends default suffix and lowercases', () => {
    assert.equal(normalizeNexusUserEmail('HanMeiMei'), 'hanmeimei@gate.me');
    assert.equal(normalizeNexusUserEmail('LI.LEI@gate.me'), 'li.lei@gate.me');
    assert.equal(normalizeNexusUserEmail('   '), '');
});

test('matchLifecycleUserByIdentity resolves exact user by userKey-derived email', () => {
    const users = [
        { id: '1', userKey: 'hanmeimei', username: '韩梅梅', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0 },
        { id: '2', userKey: 'li.lei', username: '李雷', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0 },
    ];

    assert.deepEqual(matchLifecycleUserByIdentity(users, 'HanMeiMei'), users[0]);
    assert.deepEqual(matchLifecycleUserByIdentity(users, 'li.lei@gate.me'), users[1]);
    assert.equal(matchLifecycleUserByIdentity(users, 'nobody@gate.me'), null);
});
