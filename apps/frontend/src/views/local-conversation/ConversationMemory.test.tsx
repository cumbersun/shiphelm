import { afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react';
import { conversationMemoryKey, executionPreferenceKey, readExecutionPreference, writeConversationMemory, useConversationDraft } from './conversationMemory';
import { useConversationReading } from './useConversationReading';
import { DraftImages, useImageDrafts } from './MessageImages';

afterEach(() => { cleanup(); localStorage.clear(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

test('draft text and resource choices survive switching and remount, isolated by account/task', () => {
    const first = renderHook(({ id }) => useConversationDraft('account-task', id), { initialProps: { id: 'a' } });
    act(() => { first.result.current.setText('未发送 A'); first.result.current.setContext({ skills: [{ id: 'skill', name: '测试' }], materials: [{ id: 'task:t', name: '任务说明', version: 'v1' }] }); });
    first.rerender({ id: 'b' });
    expect(first.result.current.text).toBe('');
    act(() => first.result.current.setText('未发送 B'));
    first.rerender({ id: 'a' });
    expect(first.result.current.text).toBe('未发送 A');
    first.unmount();
    const restored = renderHook(() => useConversationDraft('account-task', 'a'));
    expect(restored.result.current.text).toBe('未发送 A');
    expect(restored.result.current.context.skills[0].name).toBe('测试');
    expect(restored.result.current.context.materials).toEqual([{ id: 'task:t', name: '任务说明', version: 'v1' }]);
    const other = renderHook(() => useConversationDraft('another-account-task', 'a'));
    expect(other.result.current.text).toBe('');
});

test('send success clears only the submitted draft, preserving text typed while sending', () => {
    const { result } = renderHook(() => useConversationDraft('scope', 'c'));
    act(() => result.current.setText('原消息'));
    const sent = { text: result.current.text, context: result.current.context };
    act(() => result.current.setText('下一条消息'));
    act(() => result.current.clearSent('c', sent));
    expect(result.current.text).toBe('下一条消息');
    act(() => result.current.clearSent('c', { text: result.current.text, context: result.current.context }));
    expect(result.current.text).toBe('');
});

test('storage failure keeps in-memory draft and reports that refresh cannot restore it', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota'); });
    const { result } = renderHook(() => useConversationDraft('scope', 'c'));
    act(() => result.current.setText('不能丢失'));
    expect(result.current.text).toBe('不能丢失');
    expect(result.current.saveFailed).toBe(true);
});

function Reading({ id = 'a', activity = 'first', ready = true }: { id?: string; activity?: string; ready?: boolean }) {
    const reading = useConversationReading(conversationMemoryKey('scope', id, 'reading'), id, ready, activity);
    return <><div data-testid="scroll" ref={reading.scrollRef} onScroll={reading.onScroll}><div ref={reading.streamRef}><div data-reading-anchor="m1">历史</div><div data-reading-anchor="m2">最新</div></div></div>{reading.away && <button onClick={reading.jumpToLatest}>{reading.unread ? '有新内容' : '回到最新消息'}</button>}</>;
}
function geometry(node: HTMLElement, anchorTop = 100) {
    Object.defineProperty(node, 'clientHeight', { configurable: true, value: 200 });
    Object.defineProperty(node, 'scrollHeight', { configurable: true, value: 1000 });
    node.getBoundingClientRect = () => ({ top: 0, bottom: 200 } as DOMRect);
    node.querySelectorAll<HTMLElement>('[data-reading-anchor]').forEach((item, index) => {
        item.getBoundingClientRect = () => ({ top: anchorTop + index * 400 - node.scrollTop, bottom: anchorTop + (index + 1) * 400 - node.scrollTop } as DOMRect);
    });
}
test.each(['wheel', 'touch', 'keyboard'])('non-scrollable content keeps following after %s and follows the first long reply', (gesture) => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll');
    geometry(node);
    Object.defineProperty(node, 'scrollHeight', { configurable: true, value: 200 });
    view.rerender(<Reading />);
    if (gesture === 'wheel') fireEvent.wheel(node, { deltaY: -100 });
    if (gesture === 'touch') fireEvent.touchStart(node);
    if (gesture === 'keyboard') fireEvent.keyDown(node, { key: 'ArrowUp' });
    fireEvent.scroll(node);
    view.rerender(<Reading activity="layout update" />);
    expect(screen.queryByRole('button')).toBeNull();
    Object.defineProperty(node, 'scrollHeight', { configurable: true, value: 1000 });
    view.rerender(<Reading activity="first long reply" />);
    expect(node.scrollTop).toBe(1000);
    expect(screen.queryByRole('button')).toBeNull();
});

test('a saved detached position is cleared when the content fits the viewport', () => {
    localStorage.setItem(conversationMemoryKey('scope', 'a', 'reading')!, JSON.stringify({ atBottom: false, top: 0, offset: 0, activity: 'old' }));
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    Object.defineProperty(node, 'scrollHeight', { configurable: true, value: 200 });
    view.rerender(<Reading />);
    expect(screen.queryByRole('button')).toBeNull();
});

test('new output does not move a reader away from history; jump clears badge and follows', () => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    view.rerender(<Reading />);
    fireEvent.wheel(node, { deltaY: -100 }); node.scrollTop = 250; fireEvent.scroll(node);
    expect(screen.getByRole('button', { name: '回到最新消息' })).toBeTruthy();
    view.rerender(<Reading activity="second" />);
    expect(node.scrollTop).toBe(250);
    fireEvent.click(screen.getByRole('button', { name: '有新内容' }));
    expect(node.scrollTop).toBe(1000);
    expect(screen.queryByRole('button')).toBeNull();
    view.rerender(<Reading activity="third" />);
    expect(node.scrollTop).toBe(1000);
});

test('restores message anchor after refresh even when preceding content changes height', () => {
    const first = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    first.rerender(<Reading />);
    fireEvent.wheel(node, { deltaY: -100 }); node.scrollTop = 250; fireEvent.scroll(node);
    first.unmount();
    const second = render(<Reading ready={false} />);
    const restored = screen.getByTestId('scroll'); geometry(restored, 180);
    second.rerender(<Reading />);
    expect(restored.scrollTop).toBe(330);
    expect(screen.getByRole('button', { name: '回到最新消息' })).toBeTruthy();
});

test('conversation reading positions remain independent when switching', () => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    view.rerender(<Reading />);
    fireEvent.wheel(node, { deltaY: -100 }); node.scrollTop = 250; fireEvent.scroll(node);
    view.rerender(<Reading id="b" ready={false} />);
    view.rerender(<Reading id="b" />);
    expect(node.scrollTop).toBe(1000);
    view.rerender(<Reading ready={false} />);
    view.rerender(<Reading />);
    expect(node.scrollTop).toBe(250);
});

const reference = { id: 'a'.repeat(64), gateway_id: 'g', name: 'paste.png', mime_type: 'image/png', size_bytes: 3 };
function Images() {
    const draft = useImageDrafts('c', 'g', 'scope');
    return <><DraftImages images={draft.images} disabled={false} onRemove={draft.remove} /><button disabled={draft.blocked || !draft.references.length}>发送图片</button></>;
}
test.each([true, false])('restored images are sendable only after local content validation: %s', async (ok) => {
    localStorage.setItem(conversationMemoryKey('scope', 'c', 'images')!, JSON.stringify([{ key: 'image', name: reference.name, reference }]));
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok, blob: async () => new Blob(['png']) }));
    URL.createObjectURL = vi.fn(() => 'blob:restored'); URL.revokeObjectURL = vi.fn();
    render(<Images />);
    expect(screen.getByRole('button', { name: '发送图片' }).hasAttribute('disabled')).toBe(true);
    if (ok) await waitFor(() => expect(screen.getByRole('button', { name: '发送图片' }).hasAttribute('disabled')).toBe(false));
    else {
        await screen.findByText(/图片已失效或本机未连接/);
        expect(screen.getByRole('button', { name: '发送图片' }).hasAttribute('disabled')).toBe(true);
    }
});


test('permission preference follows the first conversation and survives sends without crossing conversations', () => {
    const draft = renderHook(({ id }) => useConversationDraft('permission-scope', id), { initialProps: { id: '' } });
    act(() => draft.result.current.setPermission('created', 'full'));
    draft.rerender({ id: 'created' });
    expect(draft.result.current.context.permissionMode).toBe('full');
    act(() => draft.result.current.clearSent('created', { text: '', context: draft.result.current.context }));
    expect(draft.result.current.context.permissionMode).toBe('full');
    draft.rerender({ id: 'other' });
    expect(draft.result.current.context.permissionMode).toBeUndefined();
    draft.unmount();
    const restored = renderHook(() => useConversationDraft('permission-scope', 'created'));
    expect(restored.result.current.context.permissionMode).toBe('full');
});

test('new conversations inherit the last explicit permission choice without changing existing conversations or other scopes', () => {
    const draft = renderHook(({ id, fresh }) => useConversationDraft('permission-task', id, fresh), { initialProps: { id: 'a', fresh: false } });
    act(() => draft.result.current.choosePermission('full'));
    draft.rerender({ id: 'b', fresh: true });
    expect(draft.result.current.context.permissionMode).toBe('full');
    act(() => draft.result.current.choosePermission('auto'));
    draft.rerender({ id: 'a', fresh: false });
    expect(draft.result.current.context.permissionMode).toBe('full');
    // Browsing an older conversation must not replace the last explicit choice.
    act(() => draft.result.current.inheritPermission(''));
    draft.rerender({ id: '', fresh: true });
    expect(draft.result.current.context.permissionMode).toBe('auto');
    draft.unmount();
    const restored = renderHook(() => useConversationDraft('permission-task', 'new-after-reload', true));
    expect(restored.result.current.context.permissionMode).toBe('auto');
    const other = renderHook(() => useConversationDraft('other-account-task', '', true));
    expect(other.result.current.context.permissionMode).toBe('ask');
    const existing = renderHook(() => useConversationDraft('permission-task', 'old-unconfigured', false));
    expect(existing.result.current.context.permissionMode).toBeUndefined();
});

test('collapsing an earlier tool group preserves the visible paragraph within the same turn', async () => {
    let resize!: ResizeObserverCallback;
    vi.stubGlobal('ResizeObserver', class {
        constructor(callback: ResizeObserverCallback) { resize = callback; }
        observe() {} disconnect() {}
    });
    function GroupReading({ ready }: { ready: boolean }) {
        const reading = useConversationReading('group-reading-test', 'group-test', ready, 'same-events');
        return <div data-testid="group-scroll" ref={reading.scrollRef} onScroll={reading.onScroll}><div ref={reading.streamRef}>
            <div data-reading-anchor="turn"><div data-reading-anchor="tools">工具组</div><div data-reading-anchor="paragraph">正在阅读的说明</div></div>
        </div></div>;
    }
    const view = render(<GroupReading ready={false} />);
    const node = screen.getByTestId('group-scroll');
    Object.defineProperty(node, 'clientHeight', { value: 200 });
    Object.defineProperty(node, 'scrollHeight', { value: 1600 });
    node.getBoundingClientRect = () => ({ top: 0, bottom: 200 } as DOMRect);
    let groupHeight = 600;
    node.querySelector<HTMLElement>('[data-reading-anchor="turn"]')!.getBoundingClientRect = () => ({ top: -node.scrollTop, bottom: 1400 - node.scrollTop } as DOMRect);
    node.querySelector<HTMLElement>('[data-reading-anchor="tools"]')!.getBoundingClientRect = () => ({ top: -node.scrollTop, bottom: groupHeight - node.scrollTop } as DOMRect);
    node.querySelector<HTMLElement>('[data-reading-anchor="paragraph"]')!.getBoundingClientRect = () => ({ top: groupHeight - node.scrollTop, bottom: groupHeight + 600 - node.scrollTop } as DOMRect);
    view.rerender(<GroupReading ready />);
    fireEvent.wheel(node, { deltaY: -100 }); node.scrollTop = 620; fireEvent.scroll(node);
    groupHeight = 100;
    act(() => resize([], {} as ResizeObserver));
    await waitFor(() => expect(node.scrollTop).toBe(120));
});

test('restoring an older reading anchor loads the missing page without overwriting its position', () => {
    const key = conversationMemoryKey('scope', 'paged', 'reading')!;
    localStorage.setItem(key, JSON.stringify({ atBottom: false, anchor: 'old:message', offset: 12, top: 300, activity: 'before' }));
    const load = vi.fn();
    function Paged({ loaded = false, loading = false }: { loaded?: boolean; loading?: boolean }) {
        const reading = useConversationReading(key, 'paged', true, loaded ? 'loaded' : 'recent', { hasOlder: !loaded, loading, load });
        return <div ref={reading.scrollRef}><div ref={reading.streamRef}>{loaded && <div data-reading-anchor="old:message">早期消息</div>}<div data-reading-anchor="recent:message">最新消息</div></div></div>;
    }
    const view = render(<Paged />);
    expect(load).toHaveBeenCalledTimes(1);
    expect(JSON.parse(localStorage.getItem(key)!).anchor).toBe('old:message');
    view.rerender(<Paged loading />);
    expect(load).toHaveBeenCalledTimes(1);
    view.rerender(<Paged loaded />);
    expect(screen.getByText('早期消息')).toBeTruthy();
    expect(load).toHaveBeenCalledTimes(1);
});


test('repeated layout scroll events do not turn off following before new content is aligned', () => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    view.rerender(<Reading />);
    fireEvent.scroll(node); fireEvent.scroll(node);
    view.rerender(<Reading activity="received" />);
    expect(node.scrollTop).toBe(1000);
    expect(screen.queryByRole('button')).toBeNull();
});

test('small upward wheel movement stays detached from the bottom across repeated scroll events', () => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    let top = 0;
    Object.defineProperty(node, 'scrollTop', { configurable: true, get: () => top, set: (value: number) => { top = Math.max(0, Math.min(800, value)); } });
    view.rerender(<Reading />);
    expect(node.scrollTop).toBe(800);
    fireEvent.wheel(node, { deltaY: -30 });
    node.scrollTop = 770;
    fireEvent.scroll(node);
    fireEvent.scroll(node);
    fireEvent.scroll(node);
    expect(node.scrollTop).toBe(770);
    view.rerender(<Reading activity="background update" />);
    expect(node.scrollTop).toBe(770);
    expect(screen.queryByRole('button')).toBeNull();
    // The visible tail does not resume following, even after more output arrives.
    const latest = node.querySelector<HTMLElement>('[data-reading-anchor="m2"]')!;
    latest.getBoundingClientRect = () => ({ top: 500 - node.scrollTop, bottom: 1100 - node.scrollTop } as DOMRect);
    view.rerender(<Reading activity="tail grew beyond viewport" />);
    expect(node.scrollTop).toBe(770);
    expect(screen.getByRole('button', { name: '有新内容' })).toBeTruthy();
    fireEvent.wheel(node, { deltaY: 30 });
    node.scrollTop = 800;
    fireEvent.scroll(node);
    expect(screen.queryByRole('button')).toBeNull();
    view.rerender(<Reading activity="following again" />);
    expect(node.scrollTop).toBe(800);
});

test('clicking reply content then completion shrink does not disable following', () => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    let height = 1000; let top = 0;
    Object.defineProperty(node, 'scrollHeight', { configurable: true, get: () => height });
    Object.defineProperty(node, 'scrollTop', { configurable: true, get: () => top, set: (value: number) => { top = Math.max(0, Math.min(height - 200, value)); } });
    view.rerender(<Reading />);
    fireEvent.pointerDown(screen.getByText('最新'));
    height = 600; top = 400; fireEvent.scroll(node);
    view.rerender(<Reading activity="completed" />);
    expect(node.scrollTop).toBe(400);
    expect(screen.queryByRole('button')).toBeNull();
});

test('completion clamps the bottom after a downward wheel without detaching', () => {
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    let height = 1000; let top = 0;
    Object.defineProperty(node, 'scrollHeight', { configurable: true, get: () => height });
    Object.defineProperty(node, 'scrollTop', { configurable: true, get: () => top, set: (value: number) => { top = Math.max(0, Math.min(height - 200, value)); } });
    view.rerender(<Reading />);
    fireEvent.wheel(node, { deltaY: 100 });
    height = 600; top = 400; fireEvent.scroll(node);
    expect(screen.queryByRole('button')).toBeNull();
    view.rerender(<Reading activity="completed" />);
    expect(node.scrollTop).toBe(400);
});


test('latest button follows the whole turn tail visibility, including files and resize, independently of following', async () => {
    let resize!: ResizeObserverCallback;
    vi.stubGlobal('ResizeObserver', class {
        constructor(callback: ResizeObserverCallback) { resize = callback; }
        observe() {} disconnect() {}
    });
    const view = render(<Reading ready={false} />);
    const node = screen.getByTestId('scroll'); geometry(node);
    const latest = node.querySelector<HTMLElement>('[data-reading-anchor="m2"]')!;
    let tail = 900;
    latest.getBoundingClientRect = () => ({ top: 500 - node.scrollTop, bottom: tail - node.scrollTop } as DOMRect);
    // A nested answer can be visible while the generated files below it are not.
    const paragraph = document.createElement('div');
    paragraph.dataset.readingAnchor = 'm2:answer';
    paragraph.getBoundingClientRect = () => ({ top: 500 - node.scrollTop, bottom: 650 - node.scrollTop } as DOMRect);
    latest.append(paragraph);
    view.rerender(<Reading />);
    fireEvent.wheel(node, { deltaY: -100 }); node.scrollTop = 700; fireEvent.scroll(node);
    expect(screen.queryByRole('button')).toBeNull();
    node.scrollTop = 699; fireEvent.scroll(node);
    expect(screen.queryByRole('button')).toBeNull();
    node.scrollTop = 600; fireEvent.scroll(node);
    expect(screen.getByRole('button', { name: '回到最新消息' })).toBeTruthy();
    node.scrollTop = 700; fireEvent.scroll(node);
    expect(screen.queryByRole('button')).toBeNull();
    tail = 1000;
    act(() => resize([], {} as ResizeObserver));
    await waitFor(() => expect(screen.getByRole('button', { name: '回到最新消息' })).toBeTruthy());
    expect(node.scrollTop).toBe(700);
    tail = 850;
    act(() => resize([], {} as ResizeObserver));
    await waitFor(() => expect(screen.queryByRole('button')).toBeNull());
    expect(node.scrollTop).toBe(700);
});

test('global permission inherits across requirements and tasks, with account and provider isolation', () => {
    const key = executionPreferenceKey('alice');
    writeConversationMemory(key, { provider: 'cursor', model: 'chosen', permissionMode: 'full' });
    const make = (scope: string, account = 'alice', provider = 'cursor') => renderHook(() => useConversationDraft(scope, '', true, { key: executionPreferenceKey(account), provider }));
    expect(make('req-a-task-a').result.current.context.permissionMode).toBe('full');
    expect(make('req-b-task-b').result.current.context.permissionMode).toBe('full');
    expect(make('req-b-task-b', 'bob').result.current.context.permissionMode).toBe('ask');
    expect(make('req-b-task-b', 'alice', 'codex').result.current.context.permissionMode).toBe('ask');
    expect(readExecutionPreference(key)).toEqual({ provider: 'cursor', model: 'chosen', permissionMode: 'full' });
});

test('global preference ignores malformed values and does not import stale task permissions', () => {
    const key = executionPreferenceKey('alice');
    writeConversationMemory(key, { provider: 'cursor', model: 'chosen', permissionMode: 'invalid' });
    expect(readExecutionPreference(key)).toBeUndefined();
    writeConversationMemory(conversationMemoryKey('task', '', 'draft'), { text: 'keep draft', context: { skills: [], permissionMode: 'full' } });
    const draft = renderHook(() => useConversationDraft('task', '', true, { key, provider: 'cursor' }));
    expect(draft.result.current.text).toBe('keep draft');
    expect(draft.result.current.context.permissionMode).toBe('ask');
});

test('new persisted conversation waits for its provider before inheriting global permissions', () => {
    const key = executionPreferenceKey('alice');
    writeConversationMemory(key, { provider: 'cursor', model: '', permissionMode: 'full' });
    const initialProps: { provider?: string } = {};
    const draft = renderHook(({ provider }) => useConversationDraft('task', 'new', true, { key, provider }), { initialProps });
    expect(draft.result.current.context.permissionMode).toBeUndefined();
    draft.rerender({ provider: 'cursor' });
    expect(draft.result.current.context.permissionMode).toBe('full');
});
