import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
    AgentComposer,
    agentMentionDisplayToken,
    detectAgentMentionQuery,
} from './AgentComposer';
import { extractFilesFromClipboard } from '@/utils/extractFilesFromClipboard';

const source = readFileSync(new URL('./AgentComposer.tsx', import.meta.url), 'utf8');
const themeSource = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');

test('renders attachment previews above the text input in a dedicated row', () => {
    const attachmentRow = source.indexOf(
        'data-agent-composer-attachments="true"',
    );
    const textArea = source.indexOf('<Input.TextArea');

    assert.ok(attachmentRow >= 0);
    assert.ok(attachmentRow < textArea);
    assert.match(source, /attachmentPreview && \(/);
    assert.match(source, /className="mb-2 flex min-w-0 gap-2 overflow-x-auto"/);
});

// ---- T62.6：输入框最大高度贴合设计稿，封顶 4 行。----

test('starts the composer at one row and caps it at 4 rows to match the design spec', () => {
    assert.match(source, /autoSize=\{\{ minRows: 1, maxRows: 4 \}\}/);
});

test('detects an @ user query only at the active cursor token', () => {
    assert.equal(
        detectAgentMentionQuery('分配给 @test-DEV', '分配给 @test-DEV'.length),
        'test-DEV',
    );
    assert.equal(detectAgentMentionQuery('查询 @test_dev', 12), 'test_dev');
    assert.equal(detectAgentMentionQuery('email@test.dev', 14), null);
});

test('uses the selected user display name instead of userKey in the draft', () => {
    assert.equal(agentMentionDisplayToken('测试-DEV'), '@测试-DEV');
});

// ---- T107：剪贴板粘贴文件 = 上传附件（截图工具截图/Finder 复制文件）。----

function fakeFile(name: string): File {
    return { name } as unknown as File;
}

function fakeClipboardData(input: {
    files?: File[];
    items?: Array<{ kind: 'file' | 'string'; file?: File }>;
}): DataTransfer {
    return {
        files: (input.files ?? []) as unknown as FileList,
        items: input.items
            ? (input.items.map((entry) => ({
                  kind: entry.kind,
                  getAsFile: () => entry.file ?? null,
              })) as unknown as DataTransferItemList)
            : undefined,
    } as unknown as DataTransfer;
}

test('extractFilesFromClipboard prefers clipboardData.files (Finder copy / screenshot tool paste)', () => {
    const file = fakeFile('screenshot.png');
    const result = extractFilesFromClipboard(fakeClipboardData({ files: [file] }));
    assert.deepEqual(result, [file]);
});

test('extractFilesFromClipboard falls back to items with kind=file (in-browser image copy)', () => {
    const file = fakeFile('image.png');
    const result = extractFilesFromClipboard(
        fakeClipboardData({ items: [{ kind: 'file', file }] }),
    );
    assert.deepEqual(result, [file]);
});

test('extractFilesFromClipboard returns empty for pure text paste (must not block normal typing)', () => {
    const result = extractFilesFromClipboard(
        fakeClipboardData({ items: [{ kind: 'string' }] }),
    );
    assert.deepEqual(result, []);
});

test('extractFilesFromClipboard returns empty when clipboard has neither files nor items', () => {
    const result = extractFilesFromClipboard(fakeClipboardData({}));
    assert.deepEqual(result, []);
});

function renderComposer(
    uiState: 'idle' | 'running' | 'waiting_user' = 'idle',
    input?: {
        draft: string;
        mentions: Array<{
            type: 'user';
            id: string;
            user_key: string;
            label: string;
        }>;
        pendingWorkflow?: {
            summary: string;
            awaiting: string;
            expires_at: string;
        };
    },
) {
    return renderToStaticMarkup(
        createElement(
            QueryClientProvider,
            { client: new QueryClient() },
            createElement(AgentComposer, {
                draft:
                    input?.draft ??
                    (uiState === 'running' ? '下一条' : '发送内容'),
                mentions: input?.mentions ?? [],
                onDraftChange: () => undefined,
                onSend: () => undefined,
                uiState,
                lastSentText: null,
                onStop: () => undefined,
                pendingWorkflow: input?.pendingWorkflow,
            }),
        ),
    );
}

test('shows the current object pending workflow above the composer', () => {
    const html = renderComposer('idle', {
        draft: '',
        mentions: [],
        pendingWorkflow: {
            summary: '给 BUG-442 添加关注人',
            awaiting: '选择或输入人员',
            expires_at: '2026-08-03T20:45:00+08:00',
        },
    });

    assert.match(html, /未完成：给 BUG-442 添加关注人/);
    assert.match(html, /等待：选择或输入人员/);
});

test('uses the BUG detail textarea implementation for mentions', () => {
    const html = renderComposer('idle', {
        draft: '查询@测试-DEV 的需求',
        mentions: [
            {
                type: 'user',
                id: 'user-1',
                user_key: 'user_dev',
                label: '测试-DEV',
            },
        ],
    });

    assert.match(html, /<textarea/);
    assert.match(html, /placeholder="输入消息… Enter 发送 · Shift\+Enter 换行"/);
    assert.match(html, /!min-h-\[21px\]/);
    assert.match(html, /!text-\[14px\]/);
    assert.match(html, /placeholder:!text-\[var\(--agent-composer-secondary-text\)\]/);
    assert.doesNotMatch(html, /contenteditable/);
});

test('renders the send action inside the Composer surface', () => {
    const html = renderComposer();
    assert.match(html, /flex flex-none flex-col gap-1\.5 px-4 pb-4/);
    assert.match(
        html,
        /data-agent-composer-surface="true"[\s\S]*<textarea[\s\S]*aria-label="发送"/,
    );
    assert.match(html, /data-agent-composer-actions="true"/);
    assert.match(html, /mt-1 flex h-8 min-w-0 items-center justify-between gap-2/);
    assert.match(html, /ant-input-sm/);
    assert.doesNotMatch(html, /!pr-12/);
    assert.doesNotMatch(html, /absolute bottom-2 right-2/);
    assert.match(html, /h-8 w-8/);
    assert.match(html, /bg-\[var\(--agent-composer-send-bg\)\]/);
    assert.match(html, /disabled:bg-\[var\(--agent-composer-send-disabled-bg\)\]/);
    assert.match(html, /M15\.9999 10\.0664/);
    assert.doesNotMatch(html, /border-t/);
    assert.doesNotMatch(source, /title=\{sendTitle\}/);
    assert.doesNotMatch(source, /const sendTitle =/);
});

test('keeps input editable but disables sending while running', () => {
    const html = renderComposer('running');
    assert.match(
        html,
        /data-agent-composer-surface="true"[\s\S]*aria-label="停止当前回复"/,
    );
    assert.match(html, /placeholder="当前任务执行中，可继续输入，待结束后手动发送…"/);
    assert.match(html, /<textarea/);
    assert.match(html, /bg-\[var\(--agent-composer-stop-bg\)\]/);
    assert.match(html, /width="9\.6"/);
    assert.doesNotMatch(html, /aria-label="发送"/);
    assert.doesNotMatch(html, /加入队列/);
});

test('does not render an explanatory line above the Composer while waiting for the user', () => {
    const html = renderComposer('waiting_user');
    assert.doesNotMatch(html, /当前回复将用于确认、取消、修改或补充/);
});

test('keeps the Composer surface shadow-free while preserving focus border feedback', () => {
    const html = renderComposer();
    const surfaceClass = html.match(
        /data-agent-composer-surface="true"[^>]*class="([^"]+)"/,
    )?.[1] ?? '';

    assert.ok(surfaceClass);
    assert.doesNotMatch(surfaceClass, /shadow|box-shadow/);
    assert.match(surfaceClass, /rounded-lg/);
    assert.match(
        surfaceClass,
        /border-\[var\(--color-line-border-subtle,var\(--app-border\)\)\]/,
    );
    assert.match(
        surfaceClass,
        /bg-\[var\(--color-bg-primary,var\(--app-surface\)\)\]/,
    );
    assert.match(
        surfaceClass,
        /focus-within:border-\[var\(--color-text-text-primary,var\(--app-text\)\)\]/,
    );
});

test('uses the Web V5 disabled send colors in dark mode and preserves the light theme tokens', () => {
    assert.match(themeSource, /--agent-composer-send-disabled-bg: #303236;/);
    assert.match(themeSource, /--agent-composer-send-disabled-fg: #484b51;/);
    assert.match(
        themeSource,
        /\[data-theme='light'\][\s\S]*--agent-composer-send-disabled-bg: var\(--color-cmpt-button-soft, #f5f6f7\);/,
    );
    assert.match(
        themeSource,
        /\[data-theme='light'\][\s\S]*--agent-composer-send-disabled-fg: var\(--color-text-text-disabled, #c4c7ca\);/,
    );
});

test('supports autoFocus so activity Abee mode can restore the caret into the input', () => {
    assert.match(source, /autoFocus\?: boolean/);
    assert.match(source, /autoFocus=\{autoFocus\}/);
    assert.match(source, /setSelectionRange\(end, end\)/);
});
