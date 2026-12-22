import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./WriteConfirmCard.tsx', import.meta.url), 'utf8');

test('uses the same primary colors as the Composer send action for confirm', () => {
    assert.match(source, /bg-\[var\(--agent-composer-send-bg\)\]/);
    assert.match(source, /text-\[var\(--agent-composer-send-fg\)\]/);
});
