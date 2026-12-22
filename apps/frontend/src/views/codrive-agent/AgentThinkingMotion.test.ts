import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(
    new URL('../../index.css', import.meta.url),
    'utf8',
);

test('animates only the Thinking label background without moving the text', () => {
    assert.match(css, /@keyframes agentThinkingLabelShimmer/);
    assert.match(
        css,
        /\.agent-thinking-shimmer-label\s*\{[\s\S]*?background-position:[\s\S]*?background-clip:\s*text;[\s\S]*?animation:\s*agentThinkingLabelShimmer/,
    );
    assert.doesNotMatch(css, /@keyframes agentThinkingLetterWave/);
    assert.doesNotMatch(css, /\.agent-thinking-shimmer-label\s*\{[^}]*transform:/);
    const shimmerRule = css.match(
        /\.agent-thinking-shimmer-label\s*\{[\s\S]*?\n\}/,
    )?.[0] ?? '';
    assert.match(shimmerRule, /rgba\(255, 255, 255, 0\.98\) 52%/);
    assert.doesNotMatch(shimmerRule, /var\(--app-accent\)/);
});

test('disables the Thinking background shimmer when reduced motion is requested', () => {
    assert.match(
        css,
        /@media \(prefers-reduced-motion: reduce\)[\s\S]*?\.agent-thinking-shimmer-label\s*\{[\s\S]*?animation:\s*none/,
    );
});

test('uses a success-color shimmer for the V5 processing label', () => {
    assert.match(
        css,
        /\.agent-processing-shimmer-label\s*\{[\s\S]*?var\(--color-function-success, #2bc235\)[\s\S]*?background-clip:\s*text;[\s\S]*?animation:\s*agentThinkingLabelShimmer/,
    );
    assert.match(
        css,
        /@media \(prefers-reduced-motion: reduce\)[\s\S]*?\.agent-processing-shimmer-label\s*\{[\s\S]*?animation:\s*none/,
    );
});
