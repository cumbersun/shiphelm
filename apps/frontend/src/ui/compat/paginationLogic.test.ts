import assert from 'node:assert/strict';
import test from 'node:test';
import { buildPaginationRange, clampPage } from './paginationLogic.ts';

test('clampPage bounds values into [1, total] and handles invalid numbers', () => {
    assert.equal(clampPage(0, 5), 1);
    assert.equal(clampPage(-3, 5), 1);
    assert.equal(clampPage(99, 5), 5);
    assert.equal(clampPage(3.9, 5), 3);
    assert.equal(clampPage(Number.NaN, 5), 1);
    assert.equal(clampPage(2, 0), 1);
});

test('buildPaginationRange returns empty array for non-positive totals and full list for small totals', () => {
    assert.deepEqual(buildPaginationRange({ total: 0, value: 1 }), []);
    assert.deepEqual(buildPaginationRange({ total: -2, value: 1 }), []);
    assert.deepEqual(buildPaginationRange({ total: 1, value: 1 }), [1]);
    assert.deepEqual(buildPaginationRange({ total: 7, value: 4 }), [1, 2, 3, 4, 5, 6, 7]);
});

test('buildPaginationRange inserts dots accurately on left, right, and both sides', () => {
    assert.deepEqual(buildPaginationRange({ total: 10, value: 1 }), [1, 2, 3, 4, 5, 'dots', 10]);
    assert.deepEqual(buildPaginationRange({ total: 10, value: 2 }), [1, 2, 3, 4, 5, 'dots', 10]);
    assert.deepEqual(buildPaginationRange({ total: 10, value: 5 }), [
        1,
        'dots',
        4,
        5,
        6,
        'dots',
        10,
    ]);
    assert.deepEqual(buildPaginationRange({ total: 10, value: 9 }), [1, 'dots', 6, 7, 8, 9, 10]);
    assert.deepEqual(buildPaginationRange({ total: 10, value: 10 }), [1, 'dots', 6, 7, 8, 9, 10]);
});

test('buildPaginationRange respects custom siblings and boundaries', () => {
    assert.deepEqual(
        buildPaginationRange({ total: 20, value: 10, siblings: 2, boundaries: 2 }),
        [1, 2, 'dots', 8, 9, 10, 11, 12, 'dots', 19, 20],
    );
});
