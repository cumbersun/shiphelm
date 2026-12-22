import assert from 'node:assert/strict';
import test from 'node:test';
import { canCreateProject } from './projectCreatePermission';

test('REQ-9603: only an explicit false from the backend disables project creation', () => {
    assert.equal(canCreateProject({ can_create_project: false }), false);
    assert.equal(canCreateProject({ can_create_project: true }), true);
});

test('REQ-9603: a missing flag (old backend during rollout, or user not loaded yet) does not disable the entry', () => {
    assert.equal(canCreateProject({}), true);
    assert.equal(canCreateProject(null), true);
    assert.equal(canCreateProject(undefined), true);
});
