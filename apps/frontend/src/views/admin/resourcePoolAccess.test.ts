import assert from 'node:assert/strict';
import test from 'node:test';
import { canAccessResourcePool } from './resourcePoolAccess';

test('resource pool access is granted to system administrators and HR or PMO users', () => {
    assert.equal(canAccessResourcePool(true, false), true);
    assert.equal(canAccessResourcePool(false, true), true);
    assert.equal(canAccessResourcePool(false, false), false);
    assert.equal(canAccessResourcePool(undefined, undefined), false);
});
