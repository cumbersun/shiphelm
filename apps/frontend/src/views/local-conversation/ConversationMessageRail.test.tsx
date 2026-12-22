import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ConversationMessageRail } from './ConversationMessageRail';
import { useConversationReading } from './useConversationReading';

let resize: (() => void)[] = [];
beforeEach(() => {
    resize = [];
    vi.stubGlobal('ResizeObserver', class { constructor(callback: () => void) { resize.push(callback); } observe() {} disconnect() {} });
    vi.stubGlobal('matchMedia', () => ({ matches: true }));
});
afterEach(() => { cleanup(); localStorage.clear(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });
const rows = [
    { id: 'u1', label: '第一轮问题', role: '用户', top: 0, height: 80 },
    { id: 'r1', label: '第一轮回复', role: '助手', top: 100, height: 900 },
    { id: 'u2', label: '第二轮问题', role: '用户', top: 1050, height: 80 },
    { id: 'r2', label: '第二轮回复', role: '助手', top: 1200, height: 400 },
];
function Fixture({ ready = false, activity = 'a', selection = 'a', items = rows }: { ready?: boolean; activity?: string; selection?: string; items?: typeof rows }) {
    const reading = useConversationReading(`rail-test:${selection}`, selection, ready, activity);
    return <div><div data-testid="viewport" ref={reading.scrollRef} onScroll={reading.onScroll}><div ref={reading.streamRef}>
        {items.map((item) => <article key={item.id} data-reading-anchor={item.id} data-message-nav={item.label} data-message-role={item.role} data-top={item.top} data-height={item.height}>{item.label}</article>)}
    </div></div><ConversationMessageRail key={selection} scrollRef={reading.scrollRef} streamRef={reading.streamRef} ready={ready} onNavigate={reading.jumpToAnchor} />
        {reading.away && <button onClick={reading.jumpToLatest}>{reading.unread ? '有新内容 · 回到最新' : '回到最新消息'}</button>}</div>;
}
function setup() {
    const view = render(<Fixture />); const viewport = screen.getByTestId('viewport'); let height = 1800; let top = 0;
    Object.defineProperties(viewport, {
        clientHeight: { configurable: true, value: 400 }, scrollHeight: { configurable: true, get: () => height },
        scrollTop: { configurable: true, get: () => top, set: (value: number) => { top = Math.max(0, Math.min(height - 400, value)); } },
    });
    viewport.getBoundingClientRect = () => ({ top: 0, bottom: 400, height: 400 } as DOMRect);
    const measure = () => viewport.querySelectorAll<HTMLElement>('[data-message-nav]').forEach((node) => {
        node.getBoundingClientRect = () => ({ top: Number(node.dataset.top) - top, bottom: Number(node.dataset.top) + Number(node.dataset.height) - top, height: Number(node.dataset.height) } as DOMRect);
    });
    measure(); view.rerender(<Fixture ready />);
    return { ...view, viewport, measure, height: (value: number) => { height = value; act(() => resize.forEach((callback) => callback())); } };
}
const navigation = () => screen.getByRole('navigation', { name: '对话快捷导航' });
const buttons = () => within(navigation()).getAllByRole('button');

test('only overflowing conversations with multiple targets have navigation', async () => {
    const view = setup(); expect(buttons()).toHaveLength(4);
    view.height(350); await waitFor(() => expect(screen.queryByRole('navigation')).toBeNull());
    view.height(1800); await waitFor(() => expect(buttons()).toHaveLength(4));
    view.rerender(<Fixture ready items={rows.slice(0, 1)} />); await waitFor(() => expect(screen.queryByRole('navigation')).toBeNull());
    view.rerender(<Fixture />); expect(screen.queryByRole('navigation')).toBeNull();
});
test('hover previews without scrolling; keyboard moves focus and Escape dismisses', () => {
    const { viewport } = setup(); const top = viewport.scrollTop;
    fireEvent.pointerEnter(buttons()[0]); expect(screen.getByRole('tooltip').textContent).toContain('第一轮问题'); expect(viewport.scrollTop).toBe(top);
    fireEvent.pointerLeave(navigation()); expect(screen.queryByRole('tooltip')).toBeNull();
    act(() => buttons()[0].focus()); fireEvent.keyDown(buttons()[0], { key: 'ArrowDown' });
    expect(document.activeElement).toBe(buttons()[1]); expect(screen.getByRole('tooltip').textContent).toContain('第一轮回复');
    fireEvent.keyDown(buttons()[1], { key: 'Escape' }); expect(screen.queryByRole('tooltip')).toBeNull();
    fireEvent.keyDown(buttons()[1], { key: 'End' }); expect(document.activeElement).toBe(buttons()[3]);
    fireEvent.scroll(navigation()); expect(screen.getByRole('tooltip').textContent).toContain(rows[3].label);
    fireEvent.keyDown(buttons()[3], { key: 'Home' }); expect(document.activeElement).toBe(buttons()[0]);
});
test('jump to long response survives output and image resize; latest resumes following', async () => {
    const view = setup(); fireEvent.click(buttons()[1]); expect(view.viewport.scrollTop).toBe(84);
    fireEvent.scroll(view.viewport); await waitFor(() => expect(buttons()[1].getAttribute('aria-current')).toBe('location'));
    view.rerender(<Fixture ready activity="new output" />); expect(view.viewport.scrollTop).toBe(84);
    expect(screen.getByRole('button', { name: '有新内容 · 回到最新' })).toBeTruthy();
    view.rerender(<Fixture ready activity="new output" items={rows.map((item) => ({ ...item, top: item.top + 150 }))} />);
    act(() => resize.forEach((callback) => callback())); await waitFor(() => expect(view.viewport.scrollTop).toBe(234));
    fireEvent.click(screen.getByRole('button', { name: '有新内容 · 回到最新' })); expect(view.viewport.scrollTop).toBe(1400);
    view.height(2000); await waitFor(() => expect(view.viewport.scrollTop).toBe(1600));
});
test('short target is centered and last response does not skip its beginning', () => {
    const { viewport } = setup(); fireEvent.click(buttons()[2]); expect(viewport.scrollTop).toBe(890);
    fireEvent.click(buttons()[3]); expect(viewport.scrollTop).toBe(1184); expect(screen.getByRole('button', { name: '回到最新消息' })).toBeTruthy();
});
test('loading older messages preserves target identity and reading position', async () => {
    const view = setup(); fireEvent.click(buttons()[1]); const before = buttons()[1];
    view.rerender(<Fixture ready activity="older" items={[{ id: 'older', label: '更早的问题', role: '用户', top: 0, height: 400 }, ...rows.map((row) => ({ ...row, top: row.top + 500 }))]} />);
    view.measure(); act(() => resize.forEach((callback) => callback()));
    await waitFor(() => expect(buttons()).toHaveLength(5)); expect(buttons()[2]).toBe(before); expect(view.viewport.scrollTop).toBe(584);
});
test('switching conversation closes preview and restores independent reading positions', () => {
    const view = setup(); fireEvent.click(buttons()[1]); fireEvent.pointerEnter(buttons()[1]);
    view.rerender(<Fixture ready selection="b" />); expect(screen.queryByRole('tooltip')).toBeNull(); expect(view.viewport.scrollTop).toBe(1400);
    view.rerender(<Fixture ready />); expect(view.viewport.scrollTop).toBe(84);
});
test('streaming during animated navigation cannot restore the old anchor', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false })); const view = setup();
    fireEvent.click(buttons()[1]); view.rerender(<Fixture ready activity="streaming" />);
    await waitFor(() => expect(view.viewport.scrollTop).toBe(84));
    view.rerender(<Fixture ready activity="more streaming" />); expect(view.viewport.scrollTop).toBe(84);
});
test('manual wheel interrupts navigation and latest cancels a pending jump', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false })); const view = setup();
    fireEvent.click(buttons()[1]); view.viewport.scrollTop = 700; fireEvent.wheel(view.viewport, { deltaY: -100 });
    view.rerender(<Fixture ready activity="interrupt" />); expect(view.viewport.scrollTop).toBe(700);
    fireEvent.click(buttons()[0]); fireEvent.click(screen.getByRole('button', { name: '有新内容 · 回到最新' }));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 280)); }); expect(view.viewport.scrollTop).toBe(1400);
});
