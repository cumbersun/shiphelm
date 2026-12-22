import assert from 'node:assert/strict';
import test from 'node:test';
import {
    resolveCompletedStepText,
    resolveThinkingPresentation,
    shouldShowEmptyConversation,
    shouldShowPendingThinking,
    stripThinkingStepTerminalPeriod,
} from './agentThinkingPresentation';
import type { ThinkingBlock } from './sse/agentStreamReducer';

function thinking(
    status: ThinkingBlock['status'],
    outcome?: ThinkingBlock['outcome'],
): ThinkingBlock {
    return {
        runId: 'run-1',
        status,
        outcome,
        summary: status === 'running' ? '正在查询并生成回复。' : '查询完成',
        steps: [
            {
                id: 'thinking-1',
                runId: 'run-1',
                kind: 'thinking',
                text: '正在理解你的请求。',
                createdAt: '2026-07-21T00:00:00Z',
            },
            {
                id: 'tool-1',
                runId: 'run-1',
                kind: 'tool',
                text: '正在查询需求状态。',
                toolName: 'query_work_items',
                toolStatus: 'running',
                createdAt: '2026-07-21T00:00:01Z',
            },
        ],
    };
}

test('running presentation highlights only the latest step', () => {
    assert.deepEqual(resolveThinkingPresentation(thinking('running')), {
        running: true,
        summary: '正在查询并生成回复。',
        metrics: null,
        currentStepId: 'tool-1',
    });
});

test('completed presentation exposes only user-facing step metrics', () => {
    assert.deepEqual(resolveThinkingPresentation(thinking('done', 'completed')), {
        running: false,
        summary: '已完成',
        metrics: '2 个处理步骤',
        currentStepId: null,
        outcome: 'completed',
    });
});

test('cancelled presentation reports termination without completing steps', () => {
    assert.deepEqual(resolveThinkingPresentation(thinking('done', 'cancelled')), {
        running: false,
        summary: '已终止',
        metrics: '2 个处理步骤',
        currentStepId: null,
        outcome: 'cancelled',
    });
});

test('completed Thinking converts standard running copy into completed copy', () => {
    const copies = [
        ['正在理解你的请求。', '理解你的请求完成'],
        ['正在读取当前页面和最近对话。', '读取当前页面和最近对话完成'],
        ['正在确认处理方式。', '确认处理方式完成'],
        ['已理解需求，正在准备所需信息。', '已理解需求，准备所需信息完成'],
        ['正在查找信息并整理结果。', '查找信息并整理结果完成'],
    ] as const;

    for (const [source, expected] of copies) {
        assert.equal(resolveCompletedStepText({
            id: source,
            runId: 'run-1',
            kind: 'thinking',
            text: source,
            createdAt: '2026-07-21T00:00:00Z',
        }), expected);
    }
});

test('completed Thinking keeps failed tool copy and normalizes generic running copy', () => {
    assert.equal(resolveCompletedStepText({
        id: 'failed-tool',
        runId: 'run-1',
        kind: 'tool',
        text: '正在查询需求状态。',
        toolStatus: 'failed',
        createdAt: '2026-07-21T00:00:00Z',
    }), '正在查询需求状态');
    assert.equal(resolveCompletedStepText({
        id: 'generic-step',
        runId: 'run-1',
        kind: 'thinking',
        text: '正在整理上下文。',
        createdAt: '2026-07-21T00:00:00Z',
    }), '整理上下文完成');
});

test('removes only terminal periods from Thinking step copy', () => {
    assert.equal(stripThinkingStepTerminalPeriod('读取上下文。'), '读取上下文');
    assert.equal(stripThinkingStepTerminalPeriod('读取上下文.'), '读取上下文');
    assert.equal(stripThinkingStepTerminalPeriod('读取上下文．'), '读取上下文');
    assert.equal(stripThinkingStepTerminalPeriod('是否继续？'), '是否继续？');
    assert.equal(stripThinkingStepTerminalPeriod('处理失败！'), '处理失败！');
    assert.equal(stripThinkingStepTerminalPeriod('仍在处理…'), '仍在处理…');
});

test('running presentation supplies a stable fallback summary', () => {
    const value = thinking('running');
    value.summary = '';

    assert.equal(resolveThinkingPresentation(value).summary, '正在处理…');
});

test('shows a pending Thinking block immediately before the first progress event', () => {
    assert.equal(shouldShowPendingThinking(true, null, null), true);
});

test('does not duplicate Thinking after progress or after the run stops', () => {
    assert.equal(shouldShowPendingThinking(true, thinking('running'), null), false);
    assert.equal(shouldShowPendingThinking(false, null, null), false);
    assert.equal(
        shouldShowPendingThinking(true, null, thinking('running')),
        false,
    );
});

test('completed Thinking from a previous run cannot suppress the latest pending state', () => {
    assert.equal(shouldShowPendingThinking(true, null, thinking('done')), true);
});

test('shows the conversation empty state only after empty history settles', () => {
    assert.equal(
        shouldShowEmptyConversation({
            messageCount: 0,
            historyStatus: 'ready',
            running: false,
            hasThinking: false,
        }),
        true,
    );
});

test('hides the conversation empty state while loading or when activity exists', () => {
    const base = {
        messageCount: 0,
        historyStatus: 'ready' as const,
        running: false,
        hasThinking: false,
    };

    assert.equal(shouldShowEmptyConversation({ ...base, historyStatus: 'loading' }), false);
    assert.equal(shouldShowEmptyConversation({ ...base, messageCount: 1 }), false);
    assert.equal(shouldShowEmptyConversation({ ...base, running: true }), false);
    assert.equal(shouldShowEmptyConversation({ ...base, hasThinking: true }), false);
});
