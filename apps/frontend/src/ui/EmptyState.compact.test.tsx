import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { EmptyState } from './EmptyState';

it('renders text only for both default and compact empty states', () => {
    const { container, rerender } = render(<EmptyState />);
    expect(screen.getByText('暂无数据')).toBeTruthy();
    expect(container.querySelector('img')).toBeNull();
    rerender(<EmptyState variant="compact" label="暂无任务" />);
    expect(screen.getByText('暂无任务')).toBeTruthy();
    expect(container.querySelector('img')).toBeNull();
});
