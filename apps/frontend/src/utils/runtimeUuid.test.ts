import assert from 'node:assert/strict';
import test from 'node:test';
import { createRuntimeUuid } from './runtimeUuid.js';

test('uses crypto.randomUUID when available', () => {
    assert.equal(createRuntimeUuid({
        randomUUID: () => 'native-random-uuid',
    }), 'native-random-uuid');
});

test('falls back to crypto.getRandomValues when randomUUID is unavailable', () => {
    assert.equal(createRuntimeUuid({
        getRandomValues: (values) => {
            values.fill(0);
            return values;
        },
    }), '00000000-0000-4000-8000-000000000000');
});

test('falls back when randomUUID exists but rejects the current context', () => {
    assert.equal(createRuntimeUuid({
        randomUUID: () => {
            throw new TypeError('secure context required');
        },
        getRandomValues: (values) => {
            values.fill(255);
            return values;
        },
    }), 'ffffffff-ffff-4fff-bfff-ffffffffffff');
});
