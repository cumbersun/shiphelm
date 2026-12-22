import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveAbeeIconAssetKey } from './abeeIconSrc';

test('resolves every weekday x theme combination to a distinct asset key', () => {
    const weekdays = ['mon', 'tue', 'wed', 'thu', 'fri'] as const;
    const themes = ['light', 'dark'] as const;
    const seen = new Set<string>();

    for (const weekday of weekdays) {
        for (const theme of themes) {
            const key = resolveAbeeIconAssetKey(weekday, theme);
            assert.ok(key, `${weekday}/${theme} should resolve to a non-null key`);
            assert.ok(!seen.has(key as string), `${weekday}/${theme} should not reuse another combo's key`);
            seen.add(key as string);
        }
    }

    assert.equal(seen.size, weekdays.length * themes.length);
});

test('falls back to null on weekends and unrecognized weekday values', () => {
    assert.equal(resolveAbeeIconAssetKey('weekend', 'light'), null);
    assert.equal(resolveAbeeIconAssetKey('weekend', 'dark'), null);
});

test('same weekday resolves distinct keys for light vs dark theme', () => {
    for (const weekday of ['mon', 'tue', 'wed', 'thu', 'fri'] as const) {
        const light = resolveAbeeIconAssetKey(weekday, 'light');
        const dark = resolveAbeeIconAssetKey(weekday, 'dark');
        assert.notEqual(light, dark, `${weekday} 的浅色版和深色版不应该是同一个 key`);
    }
});

test('asset key format matches the <weekday>-<theme> pattern used by the asset lookup table', () => {
    assert.equal(resolveAbeeIconAssetKey('mon', 'light'), 'mon-light');
    assert.equal(resolveAbeeIconAssetKey('fri', 'dark'), 'fri-dark');
});
