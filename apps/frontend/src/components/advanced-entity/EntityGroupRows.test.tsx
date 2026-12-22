import { render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { EntityGroupLoadStatus } from './EntityGroupRows';

it('shows a skeleton during first and subsequent group loads, then restores empty or retry states', () => {
    const props = { depth: 1, path: [], onRetry: vi.fn(), onLoadMore: vi.fn(), skeletonLoading: true };
    const initial = {
        rows: [] as string[],
        total: 0,
        pageSize: 10,
        hasMore: false,
        loaded: false,
        loading: true,
        refreshing: false,
    };
    const { rerender } = render(<EntityGroupLoadStatus {...props} state={initial} />);
    expect(screen.getByRole('status').textContent).toBe('');
    expect(screen.getByRole('status').getAttribute('aria-busy')).toBe('true');
    rerender(<EntityGroupLoadStatus {...props} state={{ ...initial, loading: false, loaded: true }} />);
    expect(screen.getByText('暂无数据')).toBeTruthy();
    rerender(<EntityGroupLoadStatus {...props} state={{ ...initial, loaded: true, rows: ['first'], hasMore: true }} />);
    expect(screen.getByRole('status').textContent).toBe('');
    expect(screen.queryByRole('button')).toBeNull();
    rerender(<EntityGroupLoadStatus {...props} state={{ ...initial, loading: false, error: '加载失败' }} />);
    expect(screen.queryByRole('status')).toBeNull();
    expect(screen.getByRole('button', { name: '重试' })).toBeTruthy();
});
