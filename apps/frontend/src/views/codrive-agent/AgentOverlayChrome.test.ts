import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
const css = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');
const contextSource = readFileSync(
    new URL('./AgentContextBar.tsx', import.meta.url),
    'utf8',
);
const overlayStoreSource = readFileSync(
    new URL('./store/agentOverlayStore.ts', import.meta.url),
    'utf8',
);

test('scopes pointer cursors to enabled Abee actions without overriding disabled controls', () => {
    assert.match(css, /\[data-agent-cursor-scope="true"\]/);
    assert.match(css, /button:not\(:disabled\)/);
    assert.match(css, /\[role="button"\]:not\(\[aria-disabled="true"\]\)/);
    assert.match(css, /cursor:\s*pointer;/);
});

test('keeps compact density support in the current page context bar', () => {
    assert.match(
        contextSource,
        /density\?: 'default' \| 'compact'/,
    );
    assert.match(contextSource, /data-density=\{density\}/);
    assert.match(contextSource, /density === 'compact'/);
});

test('keeps the current context dismiss action and close reset', () => {
    assert.match(contextSource, /aria-label="解除页面上下文"/);
    assert.match(contextSource, /group-hover:opacity-100/);
    assert.match(
        overlayStoreSource,
        /closeOverlay:[\s\S]*?open: false,[\s\S]*?contextDetached: false/,
    );
});

test('does not expose context ids or the history-loading copy in the context bar', () => {
    assert.doesNotMatch(contextSource, /加载历史…/);
    assert.doesNotMatch(contextSource, /`\$\{pageType\}:\$\{pageContextId/);
    assert.doesNotMatch(contextSource, /title=\{boundObjectId\}/);
    assert.doesNotMatch(contextSource, /pageType/);
});
