import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { AgentContextBar } from './AgentContextBar';

const css = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');

test('renders the page context bar without a bottom divider', () => {
    const html = renderToStaticMarkup(
        createElement(AgentContextBar, { label: '需求详情' }),
    );
    const className = html.match(
        /data-agent-context-bar="true"[^>]*class="([^"]+)"/,
    )?.[1] ?? '';

    assert.ok(className);
    assert.doesNotMatch(className, /(?:^|\s)border-b(?:\s|$)/);
    assert.doesNotMatch(className, /border-\[var\(--app-border\)\]/);
});

test('uses the V5.1 trade-buy-soft surface without the legacy glass effect', () => {
    const html = renderToStaticMarkup(
        createElement(AgentContextBar, { label: '需求详情' }),
    );
    const className = html.match(
        /data-agent-context-bar="true"[^>]*class="([^"]+)"/,
    )?.[1] ?? '';

    assert.match(className, /agent-context-glass/);
    assert.doesNotMatch(className, /bg-\[/);
    assert.match(
        css,
        /\[data-theme='light'\] \.agent-context-glass\s*\{[\s\S]*?background-color:\s*var\(--color-function-trade-buy-soft, #eaf9eb\);/,
    );
    assert.doesNotMatch(css.match(/\.agent-context-glass\s*\{[^}]*\}/)?.[0] ?? '', /backdrop-filter|box-shadow/);
});

test('matches the compact Tag03 pill and secondary context typography', () => {
    const html = renderToStaticMarkup(
        createElement(AgentContextBar, { label: '工作台', density: 'compact' }),
    );
    const contextValueClassName = html.match(
        /<span class="([^"]+)" title="工作台">工作台<\/span>/,
    )?.[1] ?? '';

    assert.match(
        html,
        /rounded-\[999px\][^\"]*bg-\[color-mix\(in_srgb,var\(--tag03,#666\)_16%,transparent\)\][^\"]*px-2[^\"]*py-1[^\"]*text-\[12px\][^\"]*text-\[var\(--tag03,#666\)\][^>]*>当前上下文</,
    );
    assert.match(contextValueClassName, /text-\[12px\]/);
    assert.match(contextValueClassName, /font-normal/);
    assert.match(contextValueClassName, /leading-\[1\.3\]/);
    assert.match(contextValueClassName, /text-\[var\(--color-text-text-secondary,#84888c\)\]/);
});

test('uses primary text for a detail name while keeping its identifier secondary', () => {
    const html = renderToStaticMarkup(
        createElement(AgentContextBar, {
            label: 'REQ-17 · 测试人员2',
            density: 'compact',
        }),
    );

    assert.match(html, /<span>REQ-17 · <\/span>/);
    assert.match(
        html,
        /<span class="text-\[var\(--color-text-text-primary,#070808\)\]">测试人员2<\/span>/,
    );
});
