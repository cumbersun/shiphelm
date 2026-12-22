import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { AgentChips } from './AgentChips';
import type { LocalAgentChip } from './constants/agentCopy';

function renderChip(kind?: LocalAgentChip['kind']): string {
    return renderToStaticMarkup(
        createElement(AgentChips, {
            chips: [{ key: kind ?? 'default', label: '快捷操作', text: '执行', kind }],
            onSelect: () => undefined,
        }),
    );
}

test('renders 28px by 12px shadow-free Chips on a deeper neutral background', () => {
    for (const kind of [undefined, 'primary', 'danger', 'question'] as const) {
        const html = renderChip(kind);
        const className = html.match(/<button[^>]*class="([^"]+)"/)?.[1] ?? '';

        assert.match(className, /(?:^|\s)h-\[28px\](?:\s|$)/);
        assert.match(className, /(?:^|\s)min-h-\[28px\](?:\s|$)/);
        assert.match(className, /(?:^|\s)gap-1(?:\s|$)/);
        assert.match(className, /(?:^|\s)px-3(?:\s|$)/);
        assert.match(className, /(?:^|\s)rounded-\[99px\](?:\s|$)/);
        assert.match(className, /(?:^|\s)font-tag(?:\s|$)/);
        assert.match(className, /(?:^|\s)text-\[12px\](?:\s|$)/);
        assert.match(className, /(?:^|\s)leading-\[1\.3\](?:\s|$)/);
        assert.doesNotMatch(className, /(?:^|\s)h-7(?:\s|$)/);
        assert.match(
            className,
            /bg-\[var\(--color-cmpt-button-soft,var\(--app-surface-alt\)\)\]/,
        );
        assert.doesNotMatch(className, /(?:^|\s)shadow-/);
        assert.doesNotMatch(className, /hover:-translate-y-px/);
        assert.doesNotMatch(className, /(?:^|\s)border(?:-|\s|$)/);
    }
});

test('uses the 8px Figma gap between suggestion Chips', () => {
    const html = renderChip();
    const listClassName = html.match(/role="list"[^>]*class="([^"]+)"/)?.[1] ?? '';

    assert.match(listClassName, /(?:^|\s)gap-2(?:\s|$)/);
    assert.doesNotMatch(listClassName, /(?:^|\s)gap-1\.5(?:\s|$)/);
});

test('uses the shared link color for primary and hover text', () => {
    const primaryClassName = renderChip('primary').match(
        /<button[^>]*class="([^"]+)"/,
    )?.[1] ?? '';
    const defaultClassName = renderChip().match(
        /<button[^>]*class="([^"]+)"/,
    )?.[1] ?? '';

    assert.match(primaryClassName, /text-\[var\(--color-link-default,#0068ff\)\]/);
    assert.match(defaultClassName, /hover:text-\[var\(--color-link-default,#0068ff\)\]/);
});

test('uses the Web V5 soft-button disabled colors without fading the whole chip', () => {
    const html = renderToStaticMarkup(
        createElement(AgentChips, {
            chips: [{ key: 'disabled', label: '我的工作', text: '我的工作' }],
            disabled: true,
            onSelect: () => undefined,
        }),
    );
    const className = html.match(/<button[^>]*class="([^"]+)"/)?.[1] ?? '';

    assert.match(className, /disabled:bg-\[var\(--color-cmpt-button-soft,#f5f6f7\)\]/);
    assert.match(className, /disabled:text-\[var\(--color-text-text-disabled,#c4c7ca\)\]/);
    assert.doesNotMatch(className, /disabled:opacity-50/);
});
