import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const layoutSource = readFileSync(new URL('./RequirementDetailV5Layout.tsx', import.meta.url), 'utf8');

test('pins the activity composer dock below the scrolling main column', () => {
    assert.match(layoutSource, /composerDock\?: ReactNode/);
    assert.match(layoutSource, /flex min-h-0 min-w-0 flex-1 flex-col/);
    assert.match(layoutSource, /\{composerDock\}/);
});

test('allows the right sidebar to shrink down to a minimum width beside compressed main content', () => {
    assert.doesNotMatch(layoutSource, /hidden[\s\S]*?md:block/);
    assert.doesNotMatch(layoutSource, /flex-col[\s\S]*?md:flex-row/);
    assert.match(layoutSource, /min-w-\[280px\] max-w-\[360px\] w-\[clamp\(280px,32%,360px\)\]/);
    assert.match(layoutSource, /min-w-\[240px\] max-w-\[280px\] w-\[280px\]/);
    assert.match(layoutSource, /flex min-h-0 flex-1 gap-10 overflow-hidden/);
    assert.match(layoutSource, /border-0 p-1/);
    assert.doesNotMatch(layoutSource, /border-0 border-l border-solid border-\[var\(--color-line-divider-strong\)\]/);
});
