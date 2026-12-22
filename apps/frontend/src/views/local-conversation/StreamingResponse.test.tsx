import { afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, renderHook } from '@testing-library/react';
import { ConversationMarkdown } from './ConversationMarkdown';
import { useStreamingText } from './useStreamingText';
import { RunTimeline } from './RunTimeline';
import type { Snapshot, RunEvent } from './session';

vi.mock('./api', () => ({ conversationAPI: { events: async () => [] } }));
vi.mock('@/ui', () => ({ InlineLoading: () => <span>加载</span> }));
vi.mock('@gate/gate-ui', () => ({ Tooltip: ({ children }: { children: React.ReactNode }) => children, showNotification: vi.fn() }));
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });
function frames() {
    vi.useFakeTimers();
    let id = 0;
    const callbacks = new Map<number, FrameRequestCallback>();
    vi.stubGlobal('requestAnimationFrame', (fn: FrameRequestCallback) => { callbacks.set(++id, fn); return id; });
    vi.stubGlobal('cancelAnimationFrame', (id: number) => callbacks.delete(id));
    let now = 0;
    vi.spyOn(performance, 'now').mockImplementation(() => now);
    return (time: number) => act(() => { now = time; const batch = [...callbacks.values()]; callbacks.clear(); batch.forEach((fn) => fn(now)); });
}

test('bursts reveal whole graphemes and catch up within a bounded window', () => {
    const frame = frames();
    const view = renderHook(({ text, streaming }) => useStreamingText(text, streaming), { initialProps: { text: '开始', streaming: true } });
    view.rerender({ text: '开始👨‍👩‍👧‍👦你好', streaming: true });
    expect(view.result.current).toBe('开始');
    frame(40);
    expect(view.result.current).toBe('开始👨‍👩‍👧‍👦');
    view.rerender({ text: '开始👨‍👩‍👧‍👦你好再见', streaming: true });
    frame(120);
    expect(view.result.current).toBe('开始👨‍👩‍👧‍👦你好再见');
});

test('stopping and authoritative correction flush text without replay; unmount cancels work', () => {
    const frame = frames();
    const view = renderHook(({ text, streaming }) => useStreamingText(text, streaming), { initialProps: { text: '开头', streaming: true } });
    view.rerender({ text: '开头尚未显示的文字', streaming: true });
    view.rerender({ text: '开头尚未显示的文字', streaming: false });
    expect(view.result.current).toBe('开头尚未显示的文字');
    view.rerender({ text: '平台校正后的最终回复', streaming: true });
    expect(view.result.current).toBe('平台校正后的最终回复');
    view.rerender({ text: '平台校正后的最终回复增加', streaming: true });
    view.unmount(); frame(200);
    expect(vi.getTimerCount()).toBe(0);
});

test('reduced motion and background rAF suspension never hold received text', () => {
    frames();
    const view = renderHook(({ text }) => useStreamingText(text, true), { initialProps: { text: '开头' } });
    view.rerender({ text: '开头后台收到的文字' });
    act(() => vi.advanceTimersByTime(120));
    expect(view.result.current).toBe('开头后台收到的文字');
    vi.stubGlobal('matchMedia', () => ({ matches: true }));
    view.rerender({ text: '开头后台收到的文字立即显示' });
    expect(view.result.current).toBe('开头后台收到的文字立即显示');
});

test('incomplete Markdown retains settled paragraph nodes and safe file interactions', () => {
    const open = vi.fn();
    const prefix = '已完成的段落。\n\n';
    const view = render(<ConversationMarkdown streaming onOpenFile={open}>{prefix + '**正在输出'}</ConversationMarkdown>);
    const first = view.container.querySelector('p');
    expect(view.container.querySelector('strong')?.textContent).toBe('正在输出');
    view.rerender(<ConversationMarkdown onOpenFile={open}>{prefix + '**正在输出完成**\n\n[文件](file:///repo/a.ts)\n\n```ts\nconst a = 1;\n```'}</ConversationMarkdown>);
    expect(view.container.querySelector('p')).toBe(first);
    expect(view.container.querySelector('pre code')?.textContent).toContain('const a = 1;');
    fireEvent.click(view.getByRole('button', { name: '文件' }));
    expect(open).toHaveBeenCalledWith('file:///repo/a.ts', undefined);
    expect(view.container.querySelector('[aria-busy]')?.getAttribute('aria-busy')).toBe('false');
});

const event = (seq: number, content: string): RunEvent => ({ run_id: 'r', seq, name: 'text.delta', data: { content } });
const state: Snapshot = { messages: [], text: '', busy: true, status: '', events: { r: [event(1, '最终回复')] } };
const run = { id: 'r', status: 'running', persisted_through_seq: 1 };
test('live completion keeps the exact reply DOM and anchor, with one copy action', async () => {
    const view = render(<RunTimeline run={run} state={state} onCancel={() => {}} />);
    const paragraph = view.getByText('最终回复');
    const anchor = paragraph.closest('[data-reading-anchor]');
    await act(async () => view.rerender(<RunTimeline run={{ ...run, status: 'completed', final_text: '最终回复' }} state={state} onCancel={() => {}} />));
    expect(view.getAllByText('最终回复')).toHaveLength(1);
    expect(view.getByText('最终回复')).toBe(paragraph);
    expect(paragraph.closest('[data-reading-anchor]')).toBe(anchor);
    expect(view.getAllByRole('button', { name: '复制回复' })).toHaveLength(1);
    fireEvent.click(view.getByRole('button', { name: '已完成' }));
    expect(view.getByText('最终回复')).toBeTruthy();
});

test('different final answer preserves progress and failed runs flush their partial text', async () => {
    frames();
    const view = render(<RunTimeline run={run} state={state} onCancel={() => {}} />);
    const changed = { ...state, events: { r: [event(1, '最终回复'), event(2, '还在输出')] } };
    view.rerender(<RunTimeline run={run} state={changed} onCancel={() => {}} />);
    await act(async () => view.rerender(<RunTimeline run={{ ...run, status: 'failed', final_text: '执行失败，结果未确认' }} state={changed} onCancel={() => {}} />));
    expect(view.getByText('最终回复还在输出')).toBeTruthy();
    expect(view.getByText('执行失败，结果未确认')).toBeTruthy();
});


test('cached Markdown links use newly available workspace callbacks and completion preview mode', () => {
    const first = vi.fn(); const latest = vi.fn();
    const text = '[文件](/repo/a.html)';
    const view = render(<ConversationMarkdown runID="r">{text}</ConversationMarkdown>);
    expect(view.getByRole('button', { name: '文件' }).hasAttribute('disabled')).toBe(true);
    view.rerender(<ConversationMarkdown runID="r" onOpenFile={first}>{text}</ConversationMarkdown>);
    fireEvent.click(view.getByRole('button', { name: '文件' }));
    expect(first).toHaveBeenCalledWith('/repo/a.html', 'r');
    view.rerender(<ConversationMarkdown runID="r" previewHTML onOpenFile={latest}>{text}</ConversationMarkdown>);
    fireEvent.click(view.getByRole('button', { name: '文件' }));
    expect(latest).toHaveBeenCalledWith('/repo/a.html', 'r', undefined, true);
    expect(first).toHaveBeenCalledTimes(1);
});
