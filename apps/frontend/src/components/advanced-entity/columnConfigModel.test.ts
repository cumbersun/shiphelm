import assert from 'node:assert/strict';
import test from 'node:test';
import { columnPinningPaused, resolveColumnPins, orderPinnedColumns, moveColumnOrder } from './columnConfigModel.js';

test('moves a column to the target position without mutating the source', () => {
    const order = ['project', 'status', 'priority', 'pm'];
    assert.deepEqual(moveColumnOrder(order, 'priority', 'project'), [
        'priority',
        'project',
        'status',
        'pm',
    ]);
    assert.deepEqual(order, ['project', 'status', 'priority', 'pm']);
});

test('moves a column toward the end of the order', () => {
    assert.deepEqual(moveColumnOrder(['project', 'status', 'priority'], 'project', 'priority'), [
        'status',
        'priority',
        'project',
    ]);
});

test('keeps the original order when either key is unavailable', () => {
    const order = ['project', 'status'];
    assert.equal(moveColumnOrder(order, 'missing', 'status'), order);
    assert.equal(moveColumnOrder(order, 'project', 'missing'), order);
});


test('distinguishes legacy defaults, explicit unpin-all and hidden pins', () => {
    const columns = [{ key: 'title', label: 'Title', fixed: 'left' as const }, { key: 'status', label: 'Status' }];
    const layout = { order: ['status', 'title'], visible: ['status', 'title'], widths: {} };
    assert.deepEqual(resolveColumnPins(layout, columns), ['title']);
    assert.deepEqual(resolveColumnPins({ ...layout, fixedLeft: [] }, columns), []);
    assert.deepEqual(resolveColumnPins({ ...layout, visible: ['status'], fixedLeft: ['title', 'status', 'invalid'] }, columns), ['status']);
    assert.deepEqual(orderPinnedColumns(layout.order, ['title']), ['title', 'status']);
});

test('pauses pinning on narrow screens or when less than 240px remains', () => {
    assert.equal(columnPinningPaused(390, 320, 100), true);
    assert.equal(columnPinningPaused(1280, 700, 500), true);
    assert.equal(columnPinningPaused(1280, 740, 500), false);
    assert.equal(columnPinningPaused(390, 320, 0), false);
});
