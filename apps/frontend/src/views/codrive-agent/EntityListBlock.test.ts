import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import { EntityListBlock } from './EntityListBlock';

function createItems(count: number): AgentEntityListItem[] {
    return Array.from({ length: count }, (_, index) => ({
        type: 'requirement',
        id: `requirement-${index + 1}`,
        title: `需求 ${index + 1}`,
        routeKey: 'requirement_detail',
    }));
}

function renderList(count: number): string {
    return renderToStaticMarkup(
        createElement(EntityListBlock, {
            items: createItems(count),
            onOpen: () => undefined,
        }),
    );
}

test('renders all entity links without a toggle when there are at most three', () => {
    const html = renderList(3);

    assert.match(html, /需求 1/);
    assert.match(html, /需求 2/);
    assert.match(html, /需求 3/);
    assert.doesNotMatch(html, /展开全部|收起/);
});

test('collapses entity links to the first three when the list is longer', () => {
    const html = renderList(5);

    assert.match(html, /需求 1/);
    assert.match(html, /需求 2/);
    assert.match(html, /需求 3/);
    assert.doesNotMatch(html, /需求 4|需求 5/);
    assert.match(html, /展开全部（共 5 条）/);
    assert.match(html, /aria-expanded="false"/);
});

// ---- T62.2/T62.3：贴合设计稿的独立圆角卡片（Radius 8px/语义化细描边），
// ---- 不再是分隔线列表。----

test('renders each entity item as its own bordered rounded card, not a divided list', () => {
    const html = renderList(2);

    assert.match(html, /rounded-lg border border-solid border-\[var\(--color-line-border-subtle,var\(--app-border\)\)\]/);
    assert.match(html, /bg-\[var\(--color-bg-secondary,var\(--app-surface-alt\)\)\]/);
    assert.match(html, /items-center gap-2 rounded-lg/);
    assert.doesNotMatch(html, /items-center gap-4 rounded-lg/);
    assert.doesNotMatch(html, /divide-y|border-t /);
});

test('renders the Figma entity icons and separates subtitle metadata into tags', () => {
    const html = renderToStaticMarkup(
        createElement(EntityListBlock, {
            items: [
                {
                    type: 'requirement',
                    id: 'requirement-1379',
                    title: '今夜有雨',
                    subtitle: 'REQ-1379 · 进行中',
                    routeKey: 'requirement_detail',
                },
                {
                    type: 'bug',
                    id: 'bug-851',
                    title: '活动列表异常',
                    subtitle: 'BUG-851 · minor',
                    routeKey: 'bug_detail',
                },
            ],
            onOpen: () => undefined,
        }),
    );

    assert.match(html, /<rect[^>]*fill="#1C429E"[^>]*fill-opacity="0.15"/);
    assert.match(html, /fill="#1C429E"/);
    assert.match(html, /fill="#DE9D12"/);
    assert.match(html, />REQ-1379<\/span>/);
    assert.match(html, />进行中<\/span>/);
    assert.match(html, />次要 P3<\/span>/);
    const metadataTags = [...html.matchAll(/<span class="([^"]*rounded-\[2px\][^"]*)">/g)];
    assert.equal(metadataTags.length, 4);
    for (const [, className] of metadataTags) {
        assert.doesNotMatch(className, /(?:^|\s)px-/);
    }
});

test('uses the shared link color for card hover text and the gray design style for list controls', () => {
    const html = renderList(5);

    assert.match(html, /group-hover:text-\[var\(--color-link-default,#0068ff\)\]/);
    assert.match(html, /font-normal leading-\[130%\] text-\[#84888C\]/);
    assert.doesNotMatch(html, /hover:underline/);
    assert.doesNotMatch(html, /group-hover:text-\[var\(--app-accent\)\]/);
});

test('renders the supplied 16px card and expand-collapse chevrons', () => {
    const html = renderList(5);

    assert.match(html, /width="16" height="16" viewBox="0 0 16 16"/);
    assert.match(html, /fill="#A0A3A7"/);
    assert.match(html, /fill="#84888C"/);
    const toggle = html.match(/<button[^>]*aria-expanded="false"[\s\S]*?<\/button>/)?.[0] ?? '';
    assert.match(html, /<div class="flex flex-col gap-2">/);
    assert.match(toggle, /mt-3/);
    assert.doesNotMatch(toggle, /(?:^|\s)py-2(?:\s|$)/);
    assert.match(toggle, /展开全部（共 5 条）[\s\S]*<svg/);
});

test('renders Bug severity and status subtitle values in Chinese', () => {
    const html = renderToStaticMarkup(
        createElement(EntityListBlock, {
            items: [
                {
                    type: 'bug',
                    id: 'bug-851',
                    title: '【codrive】测试bug修改后',
                    subtitle: 'BUG-851 · minor · handling',
                    routeKey: 'bug_detail',
                },
            ],
            onOpen: () => undefined,
        }),
    );

    assert.match(html, />BUG-851<\/span>/);
    assert.match(html, />次要 P3<\/span>/);
    assert.match(html, />处理中<\/span>/);
    assert.doesNotMatch(html, /minor|handling/);
});
