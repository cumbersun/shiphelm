import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { DataTablePagination } from './DataTablePagination';

describe('DataTablePagination', () => {
    it('passes Pagination props through to gate-ui mock', () => {
        const pages: number[] = [];
        render(
            <DataTablePagination
                pagination={{
                    total: 5,
                    value: 2,
                    onChange: (p) => pages.push(p),
                }}
                start={<span data-testid="start">共 50 条</span>}
            />,
        );

        expect(screen.getByTestId('start')).toBeTruthy();
        expect(screen.getByTestId('gate-pagination').getAttribute('data-total')).toBe('5');
        expect(screen.getByTestId('gate-pagination').getAttribute('data-value')).toBe('2');
        expect(screen.getByTestId('gate-pagination-label').textContent).toBe('2/5');

        fireEvent.click(screen.getByTestId('gate-pagination-next'));
        expect(pages).toEqual([3]);
    });

    it('renders end slot', () => {
        render(
            <DataTablePagination
                pagination={{ total: 1, value: 1 }}
                end={<span data-testid="end">extra</span>}
            />,
        );
        expect(screen.getByTestId('end')).toBeTruthy();
    });
});
