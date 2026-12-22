import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppContentSkeleton } from '@/components/AppShellSkeleton';

describe('workbench route loading', () => {
    it('keeps the integrated workbench frame and four lanes while the route loads', () => {
        const { container } = render(<MemoryRouter initialEntries={['/']}><AppContentSkeleton /></MemoryRouter>);

        expect(container.querySelector('.workbench-page-surface')).not.toBeNull();
        expect(screen.getByText('我的工作')).toBeTruthy();
        for (const label of ['待处理', '处理中', '待完成', '已完成']) {
            expect(screen.getByRole('region', { name: label })).toBeTruthy();
        }
        expect(screen.queryByText('暂无数据')).toBeNull();
    });

    it('keeps legacy message URLs on the workbench skeleton', () => {
        const { container } = render(<MemoryRouter initialEntries={['/?tab=mentions']}><AppContentSkeleton /></MemoryRouter>);

        expect(container.querySelector('.workbench-page-surface')).not.toBeNull();
        expect(screen.queryByRole('status', { name: '消息加载中' })).toBeNull();
        expect(screen.getByRole('region', { name: '待处理' })).toBeTruthy();
    });

    it('keeps other routes on their existing loading layout', () => {
        const { container } = render(<MemoryRouter initialEntries={['/project-space/requirements-v2']}><AppContentSkeleton /></MemoryRouter>);
        expect(container.querySelector('.workbench-page')).toBeNull();
    });
});
