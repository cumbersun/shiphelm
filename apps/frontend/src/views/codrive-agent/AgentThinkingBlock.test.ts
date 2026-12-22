import assert from 'node:assert/strict';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { AgentThinkingBlock } from './AgentThinkingBlock';
import type { ThinkingBlock } from './sse/agentStreamReducer';

const thinking: ThinkingBlock = {
    runId: 'run-1',
    status: 'done',
    summary: '已完成思考',
    startedAt: '2026-07-21T00:00:00Z',
    completedAt: '2026-07-21T00:00:18Z',
    steps: [
        {
            id: 'step-1',
            runId: 'run-1',
            kind: 'thinking',
            text: '正在理解你的请求。',
            createdAt: '2026-07-21T00:00:00Z',
        },
    ],
};

test('uses a balanced inline inset for Thinking and keeps completed metrics beside its summary', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, { thinking }),
    );

    const sectionClass = html.match(
        /data-agent-thinking="true"[^>]*class="([^"]+)"/,
    )?.[1] ?? '';
    assert.match(sectionClass, /(?:^|\s)mx-2(?:\s|$)/);
    assert.doesNotMatch(sectionClass, /(?:^|\s)ml-2(?:\s|$)/);
    assert.doesNotMatch(sectionClass, /(?:^|\s)-mb-1(?:\s|$)/);
    assert.match(
        html,
        /已完成[\s\S]*1 个处理步骤[\s\S]*耗时 18 秒[\s\S]*data-thinking-disclosure/,
    );
});

test('renders the Limen V5 status as a 16px Hug row with semantic status colors', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, { thinking, variant: 'limenV5' }),
    );
    const sectionClass = html.match(
        /data-agent-thinking="true"[^>]*class="([^"]+)"/,
    )?.[1] ?? '';

    assert.doesNotMatch(sectionClass, /(?:^|\s)mx-2(?:\s|$)/);
    assert.match(html, /h-4 w-fit max-w-full items-center gap-0/);
    assert.match(html, /color-text-text-secondary/);
    assert.match(html, /color-text-text-tertiary/);
    assert.match(html, /data-thinking-completed-icon="true"[\s\S]*width="16"[\s\S]*height="16"/);
    assert.match(html, /已完成[\s\S]*耗时18秒[\s\S]*1个处理步骤/);
    assert.match(html, /data-thinking-divider="true"/);
    assert.match(html, /mx-1\.5 h-2\.5 w-px/);
    assert.match(html, /color-line-divider-short-divider/);
    assert.match(html, /data-thinking-disclosure="true"/);
    assert.match(html, /data-thinking-disclosure="true"[\s\S]*width="12"[\s\S]*height="12"/);
    assert.match(html, /class="ml-0\.5 inline-flex h-4 w-3 flex-none items-center justify-center self-center leading-none"[\s\S]*data-thinking-disclosure="true"/);
    assert.match(html, /data-thinking-disclosure="true"[\s\S]*class="block size-3 flex-none"/);
    assert.match(html, /M5\.81638 7\.93921/);
    assert.match(html, /fill="#A0A3A7"/);
});

test('uses a 16px processing icon in the Limen V5 running status', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: {
                ...thinking,
                status: 'running',
                completedAt: undefined,
            },
            variant: 'limenV5',
        }),
    );

    assert.match(html, /data-thinking-processing-icon="true"/);
    assert.match(html, /class="mr-0\.5 block size-4 flex-none"/);
    assert.match(html, /viewBox="0 0 16 16"/);
    assert.doesNotMatch(html, /data:image\/svg\+xml/);
    assert.doesNotMatch(html, /anticon-clock-circle/);
});

test('uses the compact Limen step style without extra bottom padding when expanded', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking,
            variant: 'limenV5',
            defaultExpanded: true,
        }),
    );

    assert.match(html, /class="px-3 pb-0 pt-2"/);
    assert.match(html, /m-0 list-disc space-y-0 pl-4/);
    assert.match(html, /list-item py-0 pl-0 text-\[10px\] leading-\[150%\]/);
    assert.match(html, /color-text-text-secondary/);
    assert.doesNotMatch(html, /top-\[7px\]/);
    assert.doesNotMatch(html, /relative flex gap-1\.5 pl-3 py-\[3px\]/);
    assert.match(html, /M6\.18346 4\.31079/);
    assert.doesNotMatch(html, /data-thinking-disclosure="true"[\s\S]*rotate-180/);
    assert.doesNotMatch(html, /class="px-3 pb-2\.5"/);
});

test('renders a terminated Thinking without claiming the active step completed', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: {
                ...thinking,
                outcome: 'cancelled',
                steps: thinking.steps.map((step) => ({
                    ...step,
                    toolStatus: 'cancelled',
                })),
            },
            defaultExpanded: true,
        }),
    );

    assert.match(html, /已终止/);
    assert.match(html, /正在理解你的请求/);
    assert.doesNotMatch(html, /理解你的请求完成/);
});

test('renders a Chinese processing prefix before the running summary', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: {
                ...thinking,
                status: 'running',
                summary: '正在查找信息并整理结果。',
            },
        }),
    );

    assert.match(html, /class="agent-thinking-shimmer-label/);
    assert.match(html, /aria-label="处理中"/);
    assert.match(html, />处理中</);
    assert.doesNotMatch(html, /agent-thinking-wave-letter/);
    assert.doesNotMatch(html, /--agent-thinking-letter-delay/);
    assert.match(html, /：[\s\S]*正在查找信息并整理结果/);
    assert.match(html, /data-thinking-elapsed/);
    assert.match(html, /耗时/);
    assert.doesNotMatch(html, /agent-thinking-dots/);
});

test('does not expose raw tool names in expanded processing details', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: {
                ...thinking,
                status: 'running',
                steps: [
                    ...thinking.steps,
                    {
                        id: 'tool-1',
                        runId: 'run-1',
                        kind: 'tool',
                        text: '正在查找相关需求。',
                        toolName: 'codrive.requirement.list',
                        toolStatus: 'running',
                        createdAt: '2026-07-21T00:00:01Z',
                    },
                ],
            },
            defaultExpanded: true,
        }),
    );

    assert.match(html, /正在查找相关需求/);
    assert.doesNotMatch(html, /codrive\.requirement\.list/);
});

test('keeps a running Thinking block collapsed by default', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: { ...thinking, status: 'running' },
        }),
    );

    assert.match(html, /aria-expanded="false"/);
    assert.doesNotMatch(html, /<ol/);
});

test('removes terminal punctuation from the collapsed Thinking summary', () => {
    const runningHtml = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: {
                ...thinking,
                status: 'running',
                summary: '正在查询并生成回复。',
            },
        }),
    );
    const pendingHtml = renderToStaticMarkup(
        createElement(AgentThinkingBlock, { pending: true }),
    );

    assert.match(runningHtml, />正在查询并生成回复</);
    assert.doesNotMatch(runningHtml, />正在查询并生成回复。</);
    assert.match(pendingHtml, />正在理解你的请求</);
    assert.doesNotMatch(pendingHtml, />正在理解你的请求…</);
});

test('renders running Thinking without a gray background or step-ending period', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: { ...thinking, status: 'running' },
            defaultExpanded: true,
        }),
    );
    const sectionClass = html.match(
        /data-agent-thinking="true"[^>]*class="([^"]+)"/,
    )?.[1] ?? '';

    assert.match(sectionClass, /(?:^|\s)bg-transparent(?:\s|$)/);
    assert.doesNotMatch(sectionClass, /bg-\[var\(--app-surface-alt\)\]/);
    assert.doesNotMatch(sectionClass, /hover:bg-/);
    assert.match(html, />正在理解你的请求</);
    assert.doesNotMatch(html, />正在理解你的请求。</);
});

test('shows a visible countdown during the final timeout warning window', () => {
    const html = renderToStaticMarkup(
        createElement(AgentThinkingBlock, {
            thinking: {
                ...thinking,
                status: 'running',
                startedAt: new Date(Date.now() - 100_000).toISOString(),
            },
        }),
    );

    assert.match(html, /data-thinking-timeout-warning/);
    assert.match(html, /剩余 \d+ 秒/);
});
