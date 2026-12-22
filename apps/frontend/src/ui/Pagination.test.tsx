import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { Pagination } from './Pagination';

describe('Pagination', () => {
    it('hides when totalPages <= 1 and hideOnSinglePage is true by default', () => {
        const { container } = render(<Pagination total={8} pageSize={10} />);
        expect(container.firstChild).toBeNull();
    });

    it('renders when totalPages <= 1 if hideOnSinglePage is false', () => {
        render(<Pagination total={8} pageSize={10} hideOnSinglePage={false} />);
        expect(screen.getByTestId('ui-pagination')).toBeTruthy();
    });

    it('renders pagination when totalPages > 1', () => {
        render(<Pagination total={25} pageSize={10} current={1} />);
        expect(screen.getByTestId('ui-pagination')).toBeTruthy();
    });

    it('renders total text when showTotal is true or a function', () => {
        const { rerender } = render(
            <Pagination total={25} pageSize={10} current={2} showTotal hideOnSinglePage={false} />
        );
        expect(screen.getByText('共 25 条')).toBeTruthy();

        rerender(
            <Pagination
                total={25}
                pageSize={10}
                current={2}
                hideOnSinglePage={false}
                showTotal={(total, [start, end]) => `显示 ${start}-${end}，共 ${total} 项`}
            />
        );
        expect(screen.getByText('显示 11-20，共 25 项')).toBeTruthy();
    });

    it('handles quick jumper input and submission', () => {
        const onChange = vi.fn();
        render(
            <Pagination
                total={50}
                pageSize={10}
                current={1}
                showQuickJumper
                onChange={onChange}
            />
        );

        const input = screen.getByRole('spinbutton');
        expect(input).toBeTruthy();

        // Valid jump on Enter key
        fireEvent.change(input, { target: { value: '3' } });
        fireEvent.keyDown(input, { key: 'Enter', code: 'Enter' });
        expect(onChange).toHaveBeenLastCalledWith(3, 10);

        // Out-of-bounds jump should be ignored
        fireEvent.change(input, { target: { value: '999' } });
        fireEvent.blur(input);
        expect(onChange).not.toHaveBeenCalledWith(999, 10);
    });

    it('supports an explicit page size unit while preserving the default', () => {
        const { rerender } = render(<Pagination total={31} pageSize={20} showSizeChanger pageSizeUnit="个文件夹" />);
        expect(screen.getByRole('option', { name: '20 个文件夹/页' })).toBeTruthy();
        rerender(<Pagination total={31} pageSize={20} showSizeChanger />);
        expect(screen.getByRole('option', { name: '20 条/页' })).toBeTruthy();
    });

    it('handles page size changer', () => {
        const onChange = vi.fn();
        const onPageSizeChange = vi.fn();
        render(
            <Pagination
                total={100}
                pageSize={10}
                current={2}
                showSizeChanger
                onChange={onChange}
                onPageSizeChange={onPageSizeChange}
            />
        );

        const select = screen.getByRole('combobox');
        expect(select).toBeTruthy();

        fireEvent.change(select, { target: { value: '20' } });
        expect(onPageSizeChange).toHaveBeenCalledWith(20);
        expect(onChange).toHaveBeenCalledWith(1, 20);
    });
});
