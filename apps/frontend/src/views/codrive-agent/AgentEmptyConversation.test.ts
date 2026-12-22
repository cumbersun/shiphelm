import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const emptySource = readFileSync(
    new URL('./AgentEmptyConversation.tsx', import.meta.url),
    'utf8',
);

test('renders the personalized greeting with a no-name fallback', () => {
    assert.match(emptySource, /displayName\?: string \| null/);
    assert.match(emptySource, /displayName\?\.trim\(\) \?\? ''/);
    assert.match(
        emptySource,
        /<>你好\{name\}，开始与 \{AGENT_BRAND_TITLE\} 对话<\/>/,
    );
    assert.doesNotMatch(emptySource, /<strong/);
});

test('renders the approved description as two visible lines', () => {
    assert.match(
        emptySource,
        /<span className="block">\s*描述你的查询或处理需求，我会结合当前页面协助你。\s*<\/span>/,
    );
    assert.match(
        emptySource,
        /<span className="block">\s*比如：创建需求、查询进展、更新状态、催办等工作\s*<\/span>/,
    );
});

test('uses the supplied V5 AI icon and exact typography without changing the default icon', () => {
    assert.match(emptySource, /variant\?: 'default' \| 'v5'/);
    assert.match(emptySource, /h-\[72px\] w-\[72px\] rounded-2xl bg-\[var\(--color-cmpt-bluefunct-bg\)\]/);
    assert.match(emptySource, /function AgentAiTabIcon\(\)/);
    assert.match(emptySource, /<AgentAiTabIcon \/>/);
    assert.match(emptySource, /className="size-8"/);
    assert.doesNotMatch(emptySource, /data:image\/svg\+xml/);
    assert.match(emptySource, /text-\[16px\] font-semibold leading-\[130%\] text-\[var\(--color-text-text-primary\)\]/);
    assert.match(emptySource, /mt-2 max-w-\[414px\] font-tag text-\[12px\] font-normal leading-\[130%\] text-\[var\(--color-text-text-secondary\)\]/);
    assert.match(emptySource, /你好\{name\}，开始与\{AGENT_BRAND_TITLE\}对话/);
    assert.doesNotMatch(emptySource, />\s*Ai\s*<span[^>]*>\s*✦\s*<\/span>/);
    assert.match(emptySource, /<MessageSquareText size=\{23\}/);
});
