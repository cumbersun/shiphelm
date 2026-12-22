import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { PropertyMenuFeedback } from './PropertyMenuFeedback';

it('区分加载、失败重试与无匹配结果', () => {
    const retry = vi.fn();
    const { rerender } = render(<PropertyMenuFeedback loading error onRetry={retry} />);
    expect(screen.getByRole('status').textContent).toContain('加载中');
    expect(screen.queryByRole('alert')).toBeNull();
    rerender(<PropertyMenuFeedback error onRetry={retry} />);
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(retry).toHaveBeenCalledOnce();
    expect(screen.queryByText('无匹配结果')).toBeNull();
    rerender(<PropertyMenuFeedback />);
    expect(screen.getByText('无匹配结果')).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
});
