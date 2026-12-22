import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildEntityColumnWidthStorageKey,
    normalizeEntityColumnWidths,
} from './columnWidthStorage';

test('builds column width storage keys by entity, space and view', () => {
    assert.equal(
        buildEntityColumnWidthStorageKey('requirements', 'space-a', 'all'),
        'aicp.advanced-entity.column-widths.v1.requirements.space-a.all',
    );
});

test('normalizes persisted widths and removes invalid values', () => {
    assert.deepEqual(normalizeEntityColumnWidths({
        title: 42,
        status: 188.6,
        schedule: 900,
        invalid: '200',
    }), {
        title: 80,
        status: 189,
        schedule: 640,
    });
});
