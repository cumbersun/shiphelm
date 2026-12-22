import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./EmptyState.tsx', import.meta.url), 'utf8');

test('EmptyState hides the illustration and shows text only', () => {
    assert.doesNotMatch(source, /empty-(light|dark)\.svg/);
    assert.match(source, /img: \{ display: 'none' \}/);
    assert.match(source, /styles=\{TEXT_ONLY_EMPTY_STYLES\}/);
});
