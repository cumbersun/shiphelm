import assert from 'node:assert/strict';
import test from 'node:test';
import {
    mergeUserPickerOptionsWithSelectedIds,
    normalizeUserPickerSelectedIds,
} from './userSelectOptions';

test('keeps every controlled Gate UI value backed by an option', () => {
    assert.deepEqual(
        mergeUserPickerOptionsWithSelectedIds(
            [{ value: 'user-b', label: '用户 B' }],
            ['user-a'],
            [{ value: 'user-a', label: '用户 A' }],
        ),
        [
            { value: 'user-b', label: '用户 B' },
            { value: 'user-a', label: '用户 A' },
        ],
    );
});

test('falls back to the selected id when no label has ever been loaded', () => {
    assert.deepEqual(
        mergeUserPickerOptionsWithSelectedIds([], ['legacy-user']),
        [{ value: 'legacy-user', label: 'legacy-user' }],
    );
});

test('keeps the cached user label when a remote option page falls back to the selected id', () => {
    assert.deepEqual(
        mergeUserPickerOptionsWithSelectedIds(
            [{ value: 'user-a', label: 'user-a' }],
            ['user-a'],
            [{ value: 'user-a', label: '用户 A', avatarUrl: 'avatar-a.png' }],
        ),
        [{ value: 'user-a', label: '用户 A', avatarUrl: 'avatar-a.png' }],
    );
});

test('normalizes malformed selected values and option labels before Gate UI receives them', () => {
    assert.deepEqual(
        normalizeUserPickerSelectedIds(['valid-user', undefined, null, '']),
        ['valid-user'],
    );
    assert.deepEqual(
        mergeUserPickerOptionsWithSelectedIds(
            [{ value: 'valid-user', label: '' }, undefined],
            ['valid-user', undefined],
        ),
        [{ value: 'valid-user', label: 'valid-user' }],
    );
});
