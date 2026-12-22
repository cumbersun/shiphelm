import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { WorkflowEditorLayout } from './WorkflowEditorLayout';

afterEach(() => vi.restoreAllMocks());

test('resizes both panels, preserves draft content and resets each width independently', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 1200 } as DOMRect);
    const contents = (title: string) => <WorkflowEditorLayout><aside>节点</aside><main>画布</main><aside><h2>{title}</h2><input aria-label="名称" defaultValue="" /></aside></WorkflowEditorLayout>;
    const view = render(contents('基本信息'));
    const left = screen.getByRole('separator', { name: '调整节点面板宽度' });
    const right = screen.getByRole('separator', { name: '调整配置面板宽度' });
    fireEvent.change(screen.getByLabelText('名称'), { target: { value: '未保存名称' } });
    fireEvent.keyDown(left, { key: 'ArrowRight' });
    fireEvent.keyDown(right, { key: 'ArrowLeft' });
    expect(left.getAttribute('aria-valuenow')).toBe('264');
    expect(right.getAttribute('aria-valuenow')).toBe('400');
    view.rerender(contents('节点配置'));
    expect((screen.getByLabelText('名称') as HTMLInputElement).value).toBe('未保存名称');
    expect(right.getAttribute('aria-valuenow')).toBe('400');
    fireEvent.keyDown(right, { key: 'End' });
    expect(right.getAttribute('aria-valuenow')).toBe('616');
    fireEvent.doubleClick(right);
    expect(right.getAttribute('aria-valuenow')).toBe('384');
    expect(left.getAttribute('aria-valuenow')).toBe('264');
    fireEvent.keyDown(left, { key: 'Home' });
    expect(left.getAttribute('aria-valuenow')).toBe('248');
});

test('pointer drags respect width limits and leave the canvas at least 320px wide', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 1200 } as DOMRect);
    render(<WorkflowEditorLayout><aside /><main /><aside /></WorkflowEditorLayout>);
    const left = screen.getByRole('separator', { name: '调整节点面板宽度' });
    const right = screen.getByRole('separator', { name: '调整配置面板宽度' });
    left.setPointerCapture = vi.fn();
    left.hasPointerCapture = () => false;
    fireEvent.pointerDown(left, { button: 0, clientX: 248, pointerId: 1 });
    fireEvent.pointerMove(left, { clientX: 300, pointerId: 1 });
    expect(left.getAttribute('aria-valuenow')).toBe('300');
    fireEvent.pointerMove(left, { clientX: 2000, pointerId: 1 });
    expect(left.getAttribute('aria-valuenow')).toBe('360');
    fireEvent.pointerUp(left, { pointerId: 1 });
    fireEvent.keyDown(right, { key: 'End' });
    expect(1200 - Number(left.getAttribute('aria-valuenow')) - Number(right.getAttribute('aria-valuenow'))).toBe(320);
});

test('narrow layouts hide drag handles and restore widths and draft on expansion', () => {
    let width = 1200;
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(() => ({ width }) as DOMRect);
    const { container } = render(<WorkflowEditorLayout><aside /><main /><aside><input aria-label="描述" /></aside></WorkflowEditorLayout>);
    fireEvent.keyDown(screen.getByRole('separator', { name: '调整配置面板宽度' }), { key: 'ArrowLeft' });
    fireEvent.change(screen.getByLabelText('描述'), { target: { value: '草稿描述' } });
    width = 700;
    fireEvent(window, new Event('resize'));
    expect(container.querySelector('[data-compact]')).not.toBeNull();
    expect(screen.queryByRole('separator')).toBeNull();
    width = 1200;
    fireEvent(window, new Event('resize'));
    expect(screen.getByRole('separator', { name: '调整配置面板宽度' }).getAttribute('aria-valuenow')).toBe('400');
    expect((screen.getByLabelText('描述') as HTMLInputElement).value).toBe('草稿描述');
});
