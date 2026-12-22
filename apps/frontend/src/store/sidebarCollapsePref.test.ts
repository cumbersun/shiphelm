import assert from 'node:assert/strict';
import test from 'node:test';
import { readSidebarCollapsePref } from './sidebarCollapsePref.js';

function installLocalStorage(value: string | null) {
    (globalThis as { window?: unknown }).window = {
        localStorage: {
            getItem: () => value,
        },
    };
}

test('defaults to expanded when no sidebar preference has been saved', () => {
    installLocalStorage(null);

    assert.equal(readSidebarCollapsePref(), false);
});

test('restores a previously saved sidebar preference', () => {
    installLocalStorage('true');
    assert.equal(readSidebarCollapsePref(), true);

    installLocalStorage('false');
    assert.equal(readSidebarCollapsePref(), false);
});

test('defaults to expanded when localStorage is unavailable', () => {
    (globalThis as { window?: unknown }).window = {
        get localStorage() {
            throw new Error('localStorage unavailable');
        },
    };

    assert.equal(readSidebarCollapsePref(), false);
});
