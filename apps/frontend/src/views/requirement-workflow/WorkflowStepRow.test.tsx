import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowStepRow } from './WorkflowStepRow';

beforeEach(() => vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
function mount(locked = false) {
    const select = vi.fn();
    render(<ThemeProvider><WorkflowStepRow node={{ id: 'context', name: '上下文检索', type: 'agent', nodeCategory: 'EXECUTION', description: '查找相关业务资料', outputs: [{ id: 'rules', name: '业务规则', type: 'FILE', required: true }] }} status={locked ? 'LOCKED' : 'READY'} selected={!locked} onSelect={select} /></ThemeProvider>);
    return { select, trigger: screen.getByRole('button', { name: /上下文检索/ }).parentElement! };
}
test('delayed preview shows metadata without selecting; Escape dismisses', async () => {
    const { trigger, select } = mount();
    fireEvent.mouseEnter(trigger);
    expect(screen.queryByRole('tooltip')).toBeNull();
    const preview = await screen.findByRole('tooltip');
    expect(preview.textContent).toContain('状态：待确认');
    expect(preview.textContent).toContain('类型：业务执行');
    expect(preview.textContent).toContain('查找相关业务资料');
    expect(preview.textContent).toContain('产物：业务规则');
    expect(select).not.toHaveBeenCalled();
    fireEvent.mouseLeave(trigger); fireEvent.mouseEnter(preview);
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});
test('locked nodes support keyboard preview without allowing entry; scrolling dismisses', async () => {
    const { trigger, select } = mount(true);
    expect(trigger.tabIndex).toBe(0);
    fireEvent.focus(trigger);
    expect((await screen.findByRole('tooltip')).textContent).toContain('完成前序节点后可进入');
    const button = screen.getByRole('button', { name: /上下文检索/ });
    expect(button.hasAttribute('disabled')).toBe(true);
    fireEvent.click(button);
    expect(select).not.toHaveBeenCalled();
    fireEvent.scroll(window);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});
test('quick pass does not open preview; available node click selects and dismisses', async () => {
    const { trigger, select } = mount();
    fireEvent.mouseEnter(trigger); fireEvent.mouseLeave(trigger);
    await new Promise(resolve => setTimeout(resolve, 450));
    expect(screen.queryByRole('tooltip')).toBeNull();
    fireEvent.focus(screen.getByRole('button', { name: /上下文检索/ }));
    await screen.findByRole('tooltip');
    fireEvent.click(screen.getByRole('button', { name: /上下文检索/ }));
    expect(select).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});

test('activity changes keep completed color semantics and expose concise summary', async () => {
    const node = { id: 'n', name: '生成文档' };
    const select = vi.fn();
    const view = render(<ThemeProvider><WorkflowStepRow node={node} status="CONFIRMED" selected onSelect={select} activity={{ running: true, summary: '执行中 1 · 失败 1' }} /></ThemeProvider>);
    let dot = screen.getByRole('img');
    expect(dot.getAttribute('data-status')).toBe('confirmed');
    expect(dot.getAttribute('data-executing')).toBe('true');
    expect(dot.getAttribute('aria-label')).toContain('执行中 1 · 失败 1');
    fireEvent.click(screen.getByRole('button', { name: /生成文档/ }));
    expect(select).toHaveBeenCalledOnce();
    view.rerender(<ThemeProvider><WorkflowStepRow node={node} status="CONFIRMED" selected onSelect={select} activity={{ running: false, summary: '连接中断，执行状态待同步' }} /></ThemeProvider>);
    dot = screen.getByRole('img');
    expect(dot.hasAttribute('data-executing')).toBe(false);
    expect(dot.getAttribute('data-status')).toBe('confirmed');
    fireEvent.focus(screen.getByRole('button', { name: /生成文档/ }));
    expect((await screen.findByRole('tooltip')).textContent).toContain('连接中断，执行状态待同步');
});
