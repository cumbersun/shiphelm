import assert from 'node:assert/strict';
import test from 'node:test';
import { shouldRenderEntityGroupLoadStatus } from './useEntityCursorGrouping';

test('hides the grouped load status row after all rows are loaded', () => {
    assert.equal(shouldRenderEntityGroupLoadStatus({
        rows: [{ id: '1' }],
        total: 1,
        pageSize: 50,
        hasMore: false,
        loaded: true,
        loading: false,
        refreshing: false,
    }), false);
});

test('keeps the grouped load status row while more rows are available', () => {
    assert.equal(shouldRenderEntityGroupLoadStatus({
        rows: [{ id: '1' }],
        total: 100,
        pageSize: 50,
        hasMore: true,
        loaded: true,
        loading: false,
        refreshing: false,
    }), true);
});

test('keeps the grouped load status row hidden while silently refreshing loaded rows', () => {
    assert.equal(shouldRenderEntityGroupLoadStatus({
        rows: [{ id: '1' }],
        total: 1,
        pageSize: 50,
        hasMore: false,
        loaded: true,
        loading: false,
        refreshing: true,
    }), false);
});
