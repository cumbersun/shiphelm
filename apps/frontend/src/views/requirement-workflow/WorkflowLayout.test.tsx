import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { WorkflowLayout, WorkflowSidebar, WorkflowResultPanel, workflowWidths } from './WorkflowLayout';

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

test('panel limits preserve a readable conversation across container sizes', () => {
    for (const available of [901, 1024, 1440, 1920]) {
        for (const left of [undefined, 0, 270, 2000]) {
            for (const right of [undefined, 0, 500, 2000]) {
                const layout = workflowWidths(available, left, right);
                expect(layout.left).toBeGreaterThanOrEqual(180);
                expect(layout.left).toBeLessThanOrEqual(layout.leftMax);
                expect(layout.right).toBeGreaterThanOrEqual(300);
                expect(available - layout.left - layout.right).toBeGreaterThanOrEqual(420);
            }
        }
    }
});

function Contents({ step = '表单' }: { step?: string }) {
    return <><WorkflowSidebar><div className="wf-side-title">步骤</div></WorkflowSidebar><main>对话</main><WorkflowResultPanel key={step} label="产物"><header>产物</header>{step}<input aria-label="草稿" defaultValue="" /></WorkflowResultPanel></>;
}

test('both widths survive step switches, support limits and reset independently', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 1200 } as DOMRect);
    const view = render(<WorkflowLayout><Contents /></WorkflowLayout>);
    const left = screen.getByRole('separator', { name: '调整 Workflow 步骤宽度' });
    const right = screen.getByRole('separator', { name: '调整 Workflow 产物面板宽度' });
    fireEvent.keyDown(left, { key: 'ArrowRight' });
    fireEvent.keyDown(right, { key: 'ArrowLeft' });
    expect(left.getAttribute('aria-valuenow')).toBe('246');
    expect(right.getAttribute('aria-valuenow')).toBe('448');
    view.rerender(<WorkflowLayout><Contents step="文档" /></WorkflowLayout>);
    const nextRight = screen.getByRole('separator', { name: '调整 Workflow 产物面板宽度' });
    expect(nextRight.getAttribute('aria-valuenow')).toBe('448');
    fireEvent.keyDown(nextRight, { key: 'End' });
    expect(nextRight.getAttribute('aria-valuenow')).toBe('534');
    fireEvent.doubleClick(nextRight);
    expect(nextRight.getAttribute('aria-valuenow')).toBe('432');
    expect(left.getAttribute('aria-valuenow')).toBe('246');
    fireEvent.keyDown(left, { key: 'Enter' });
    expect(left.getAttribute('aria-valuenow')).toBe('230');
});

test('narrow containers preserve chat and restore widths when expanded', () => {
    let width = 1200;
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(() => ({ width }) as DOMRect);
    const { container } = render(<WorkflowLayout><Contents /></WorkflowLayout>);
    fireEvent.keyDown(screen.getByRole('separator', { name: '调整 Workflow 步骤宽度' }), { key: 'ArrowRight' });
    width = 700;
    fireEvent(window, new Event('resize'));
    expect(container.querySelector('[data-compact]')).not.toBeNull();
    expect(screen.queryByRole('separator', { name: '调整 Workflow 产物面板宽度' })).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(container.querySelector('main')?.closest('[inert]')).toBeNull();
    width = 1200;
    fireEvent(window, new Event('resize'));
    expect(container.querySelector('[data-compact]')).toBeNull();
    expect(screen.getByRole('separator', { name: '调整 Workflow 步骤宽度' }).getAttribute('aria-valuenow')).toBe('246');
});


test('collapse controls preserve drafts and resized widths and release layout space', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 1200 } as DOMRect);
    const target = document.createElement('div'); document.body.append(target);
    const view = render(<WorkflowLayout controlsTarget={target}><Contents /></WorkflowLayout>);
    expect(screen.queryByRole('button', { name: '关闭 Workflow 产物面板' })).toBeNull();
    expect(screen.queryByRole('button', { name: '返回对话' })).toBeNull();
    expect(target.querySelector('[aria-label="面板布局"]')).not.toBeNull();
    expect(target.contains(screen.getByRole('button', { name: '折叠Workflow 步骤' }))).toBe(true);
    expect(target.contains(screen.getByRole('button', { name: '折叠Workflow 产物面板' }))).toBe(true);
    const left = screen.getByRole('separator', { name: '调整 Workflow 步骤宽度' });
    fireEvent.keyDown(left, { key: 'ArrowRight' });
    fireEvent.change(screen.getByLabelText('草稿'), { target: { value: '尚未提交' } });
    fireEvent.click(screen.getByRole('button', { name: '折叠Workflow 步骤' }));
    fireEvent.click(screen.getByRole('button', { name: '折叠Workflow 产物面板' }));
    expect(screen.queryByRole('separator')).toBeNull();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.getByRole('button', { name: '展开Workflow 步骤' }).closest('.workspace-panel-controls')).not.toBeNull();
    expect(screen.getByRole('button', { name: '展开Workflow 产物面板' }).closest('.workspace-panel-controls')).not.toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 步骤' }));
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 产物面板' }));
    expect(screen.getByLabelText('草稿').getAttribute('value')).toBe('');
    expect((screen.getByLabelText('草稿') as HTMLInputElement).value).toBe('尚未提交');
    expect(left.getAttribute('aria-valuenow')).toBe('246');
    view.unmount(); expect(target.children.length).toBe(0); target.remove();
});

test('narrow right panel opens below chat without blocking input and preserves drafts', () => {
    let width = 659;
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(() => ({ width }) as DOMRect);
    const view = render(<WorkflowLayout><Contents /></WorkflowLayout>);
    expect(screen.getByRole('button', { name: '展开Workflow 产物面板' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 产物面板' }));
    expect(view.container.querySelector('.wf-workspace')?.getAttribute('data-bottom')).toBe('right');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(view.container.querySelector('[inert]')).toBeNull();
    expect(screen.getByRole('button', { name: '展开Workflow 步骤' })).toBeTruthy();
    fireEvent.change(screen.getByLabelText('草稿'), { target: { value: '未保存' } });
    fireEvent.keyDown(screen.getByLabelText('草稿'), { key: 'Escape' });
    expect(screen.queryByRole('textbox', { name: '草稿' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 产物面板' }));
    expect((screen.getByLabelText('草稿') as HTMLInputElement).value).toBe('未保存');
    width = 800; fireEvent(window, new Event('resize'));
    expect(view.container.querySelector('.wf-workspace')?.hasAttribute('data-bottom')).toBe(false);
    expect(screen.getByRole('button', { name: '展开Workflow 步骤' })).toBeTruthy();
    const resize = screen.getByRole('separator', { name: '调整 Workflow 产物面板宽度' });
    fireEvent.keyDown(resize, { key: 'End' });
    expect(resize.getAttribute('aria-valuenow')).toBe('380');
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 步骤' }));
    expect(screen.getByRole('button', { name: '展开Workflow 产物面板' })).toBeTruthy();
});

test('very narrow left navigation opens below chat and can switch to right content', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 400 } as DOMRect);
    const view = render(<WorkflowLayout><Contents /></WorkflowLayout>);
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 步骤' }));
    expect(view.container.querySelector('.wf-workspace')?.getAttribute('data-bottom')).toBe('left');
    fireEvent.click(screen.getByRole('button', { name: '展开Workflow 产物面板' }));
    expect(view.container.querySelector('.wf-workspace')?.getAttribute('data-bottom')).toBe('right');
    expect(screen.getByRole('button', { name: '展开Workflow 步骤' })).toBeTruthy();
    expect(view.container.querySelector('[inert]')).toBeNull();
});
