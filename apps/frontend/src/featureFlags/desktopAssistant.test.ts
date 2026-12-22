import assert from 'node:assert/strict';
import test from 'node:test';
import { isDesktopAssistantEntryEnabled, isDesktopAssistantVisibleForCurrentClient } from './desktopAssistant.js';

test('retired desktop assistant entry cannot be enabled', () => {
    assert.equal(isDesktopAssistantEntryEnabled(), false);
});

test('desktop assistant stays hidden without changing browser visibility policy', () => {
    const original = Object.getOwnPropertyDescriptor(globalThis, 'window');
    try {
        Object.defineProperty(globalThis, 'window', { configurable: true, value: { aicpDesktop: { isDesktop: true } } });
        assert.equal(isDesktopAssistantVisibleForCurrentClient(), false);
        Object.defineProperty(globalThis, 'window', { configurable: true, value: {} });
        assert.equal(isDesktopAssistantVisibleForCurrentClient(), true);
    } finally {
        if (original) Object.defineProperty(globalThis, 'window', original);
        else Reflect.deleteProperty(globalThis, 'window');
    }
});
