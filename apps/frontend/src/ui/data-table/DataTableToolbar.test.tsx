import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { DataTableToolbar } from './DataTableToolbar';

describe('DataTableToolbar', () => {
    it('renders title, description, start and end slots', () => {
        render(
            <DataTableToolbar
                title="空间列表"
                description="可搜索"
                start={<div data-testid="start">tabs</div>}
                end={<button type="button">新建</button>}
            />,
        );

        expect(screen.getByText('空间列表').textContent).toBe('空间列表');
        expect(screen.getByText('可搜索').textContent).toBe('可搜索');
        expect(screen.getByTestId('start')).toBeTruthy();
        expect(screen.getByText('新建')).toBeTruthy();
    });

    it('children mode bypasses structured slots', () => {
        render(
            <DataTableToolbar>
                <span data-testid="custom">自定义工具区</span>
            </DataTableToolbar>,
        );
        expect(screen.getByTestId('custom')).toBeTruthy();
        expect(screen.queryByText('空间列表')).toBeNull();
    });

    it('merges className onto root', () => {
        const { container } = render(<DataTableToolbar title="T" className="my-toolbar" />);
        expect((container.firstElementChild as HTMLElement).className).toMatch(/my-toolbar/);
    });
});
