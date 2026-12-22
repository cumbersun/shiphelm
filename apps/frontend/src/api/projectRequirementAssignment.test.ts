import assert from 'node:assert/strict';
import test from 'node:test';
import { canAssignRequirementToProject } from './projectRequirementAssignment';

test('new requirement ownership excludes terminal and deleted projects', () => {
    for (const status of ['closed', 'cancelled', 'terminated', 'completed', 'DONE', ' Closed ']) {
        assert.equal(canAssignRequirementToProject({ status }), false, status);
    }
    assert.equal(canAssignRequirementToProject({ status: 'executing', deletedAt: 123 }), false);
    for (const status of ['planning', 'pending_approval', 'approved', 'executing', 'verifying', 'pending_closure', 'in_progress']) {
        assert.equal(canAssignRequirementToProject({ status }), true, status);
    }
});
