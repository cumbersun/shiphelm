import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { SidebarGlide } from '@/components/sidebar/SidebarGlide';
import { WorkflowStepRow } from './WorkflowStepRow';
import { WorkflowSidebarTransition } from './WorkflowSidebarTransition';

beforeEach(() => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
test('glide follows node rows without changing selection or preventing immediate click', () => {
    const select = vi.fn();
    const { container } = render(<ThemeProvider><SidebarGlide className="wf-steps">
        <WorkflowStepRow node={{ id: 'a', name: '检查' }} status="CONFIRMED" selected onSelect={select} />
        <WorkflowStepRow node={{ id: 'b', name: '文档' }} status="READY" selected={false} onSelect={select} />
    </SidebarGlide></ThemeProvider>);
    const nav = container.querySelector('.wf-steps')!;
    vi.spyOn(nav, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0 } as DOMRect);
    const rows = container.querySelectorAll('.wf-step-row');
    rows.forEach((row, i) => vi.spyOn(row, 'getBoundingClientRect').mockReturnValue({ left: 8, top: i * 44, width: 197, height: 28 } as DOMRect));
    fireEvent.pointerOver(screen.getByRole('button', { name: /检查/ }), { pointerType: 'mouse' });
    fireEvent.pointerOver(screen.getByRole('button', { name: /文档/ }), { pointerType: 'mouse' });
    const layer = nav.querySelector('[data-sidebar-glide-layer]') as HTMLElement;
    expect(layer.style.transform).toBe('translate(8px, 44px)');
    expect(layer.dataset.travel).toBe('true');
    expect(screen.getByRole('button', { name: /检查/ }).getAttribute('aria-current')).toBe('step');
    fireEvent.click(screen.getByRole('button', { name: /文档/ }));
    expect(select).toHaveBeenCalledOnce();
    fireEvent.pointerLeave(nav);
    expect(layer.style.opacity).toBe('0');
});
test('new panel is immediately interactive while exiting panel is hidden and inert', async () => {
    const click = vi.fn();
    const view = render(<WorkflowSidebarTransition viewKey="steps"><button>节点</button></WorkflowSidebarTransition>);
    view.rerender(<WorkflowSidebarTransition viewKey="chats"><button onClick={click}>会话</button></WorkflowSidebarTransition>);
    fireEvent.click(screen.getByRole('button', { name: '会话' }));
    expect(click).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: '节点' })).toBeNull();
    const exiting = view.container.querySelector<HTMLElement>('[data-exiting]');
    if (exiting) expect(exiting.inert).toBe(true);
    await waitFor(() => expect(view.container.querySelectorAll('.wf-sidebar-view')).toHaveLength(1));
});
