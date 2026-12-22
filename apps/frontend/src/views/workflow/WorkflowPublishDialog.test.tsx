import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { WorkflowPublishDialog } from './WorkflowPublishDialog';

describe('WorkflowPublishDialog', () => {
    it('publishes without selecting a template or default binding', () => {
        const onPublish = vi.fn();
        render(<WorkflowPublishDialog open onOpenChange={vi.fn()} publishing={false} onPublish={onPublish} />);
        expect(screen.queryByRole('combobox')).toBeNull();
        expect(screen.queryByRole('checkbox')).toBeNull();
        expect(screen.getByText(/已有任务继续使用原发布版本/)).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '确认发布' }));
        expect(onPublish).toHaveBeenCalledWith({});
    });
    it('shows server errors and permits retry', () => {
        const onPublish = vi.fn();
        render(<WorkflowPublishDialog open onOpenChange={vi.fn()} publishing={false} onPublish={onPublish} error="发布失败" />);
        expect(screen.getByRole('alert').textContent).toBe('发布失败');
        fireEvent.click(screen.getByRole('button', { name: '确认发布' }));
        expect(onPublish).toHaveBeenCalledOnce();
    });
    it('blocks duplicate submissions while publishing', () => {
        const onPublish = vi.fn();
        render(<WorkflowPublishDialog open onOpenChange={vi.fn()} publishing onPublish={onPublish} />);
        fireEvent.click(screen.getByRole('button', { name: '确认发布' }));
        expect(onPublish).not.toHaveBeenCalled();
    });
});
