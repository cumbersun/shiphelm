import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { WorkItemDrawerActions } from './WorkItemDrawerActions';

describe('task drawer actions', () => {
    it('keeps close, fullscreen and copy as distinct accessible actions', () => {
        const close = vi.fn(); const toggle = vi.fn(); const copy = vi.fn();
        const { rerender } = render(<WorkItemDrawerActions onClose={close} onToggleFullscreen={toggle} onCopyLink={copy} fullscreen={false} />);
        fireEvent.click(screen.getByRole('button', { name: '关闭任务详情' }));
        expect(close).toHaveBeenCalledOnce(); expect(toggle).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '全屏' })); expect(toggle).toHaveBeenCalledOnce();
        fireEvent.click(screen.getByRole('button', { name: '复制任务链接' })); expect(copy).toHaveBeenCalledOnce();
        rerender(<WorkItemDrawerActions onClose={close} onToggleFullscreen={toggle} onCopyLink={copy} fullscreen />);
        expect(screen.getByRole('button', { name: '取消全屏' })).toBeTruthy();
    });
});
