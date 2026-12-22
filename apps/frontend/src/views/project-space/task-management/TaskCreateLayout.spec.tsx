import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { TaskCreateLayout } from './TaskCreateLayout';

afterEach(() => { vi.restoreAllMocks(); localStorage.clear(); });

test('新建属性栏调宽并记忆，不丢失表单草稿，支持恢复默认', () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return new DOMRect(0, 0, this.tagName === 'ASIDE' ? Number.parseFloat(this.style.width) || 284 : 1000, 700);
    });
    const form = <TaskCreateLayout sidebar={<input aria-label="属性草稿" defaultValue="0.5" />}><section><input aria-label="标题草稿" /></section></TaskCreateLayout>;
    const view = render(form);
    const title = screen.getByRole('textbox', { name: '标题草稿' });
    const estimate = screen.getByRole('textbox', { name: '属性草稿' });
    fireEvent.change(title, { target: { value: '待创建的任务' } });
    const handle = screen.getByRole('separator', { name: '调整属性面板宽度' });
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    expect((screen.getByLabelText('新建任务属性') as HTMLElement).style.width).toBe('308px');
    expect(screen.getByLabelText('标题草稿')).toBe(title);
    expect(screen.getByLabelText('属性草稿')).toBe(estimate);
    expect((title as HTMLInputElement).value).toBe('待创建的任务');
    fireEvent.keyDown(handle, { key: 'End' });
    expect(localStorage.getItem('codrive:drawer-width:task-create-properties')).toBe('480');
    view.unmount();
    render(form);
    expect((screen.getByLabelText('新建任务属性') as HTMLElement).style.width).toBe('480px');
    fireEvent.keyDown(screen.getByRole('separator'), { key: 'Enter' });
    expect(localStorage.getItem('codrive:drawer-width:task-create-properties')).toBeNull();
});
