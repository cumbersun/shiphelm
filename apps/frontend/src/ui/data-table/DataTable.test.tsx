import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { DataTable } from './DataTable';
import { createActionColumn, createDataTableColumn } from './dataTable.column';
import type { DataTableColumnDef } from './dataTable.types';

type Row = { id: string; name: string; status: string };

const rows: Row[] = [
    { id: '1', name: 'Alpha', status: 'active' },
    { id: '2', name: 'Beta', status: 'inactive' },
];

const baseColumns = [
    createDataTableColumn<Row>({
        accessorKey: 'name',
        header: '名称',
        width: 160,
    }),
    createDataTableColumn<Row>({
        accessorKey: 'status',
        header: '状态',
        width: 100,
    }),
    createActionColumn<Row>({
        cell: ({ row }) => (
            <button
                type="button"
                data-testid={`edit-${row.original.id}`}
                onClick={(e) => e.stopPropagation()}
            >
                编辑
            </button>
        ),
    }),
];

describe('DataTable', () => {
    it('fixedHeader 把表头放在滚动区外，两张表共用列宽，滚动区只含内容', () => {
        const { container } = render(<DataTable data={rows} columns={baseColumns} getRowId={(r) => r.id} fixedHeader />);
        const header = container.querySelector('[data-dt-fixed-header]') as HTMLElement;
        expect(header).toBeTruthy();
        expect(header.querySelectorAll('thead th').length).toBe(3);
        const body = header.nextElementSibling as HTMLElement;
        expect(body.querySelector('thead')).toBeNull();
        expect(body.querySelector('tbody')?.textContent).toContain('Alpha');
        const widths = (root: Element) => [...root.querySelectorAll('col')].map((col) => (col as HTMLElement).style.width);
        expect(widths(body)).toEqual(['160px', '100px', widths(body)[2]]);
        expect(widths(header).slice(0, 3)).toEqual(widths(body));
        expect(screen.getByText('名称')).toBeTruthy();
    });

    it('fixedHeader 下跨列单元格（分组行）不带单列宽度，列宽只由 colgroup 决定', () => {
        type GroupRow = Row & { group?: boolean };
        const data: GroupRow[] = [{ id: 'g', name: '分组', status: '', group: true }, ...rows];
        const columns: DataTableColumnDef<GroupRow>[] = [
            { id: 'name', header: '名称', cell: ({ row }) => row.original.name, meta: { width: 160, colSpan: ({ row }) => (row.original.group ? 2 : 1) } },
            { id: 'status', header: '状态', cell: ({ row }) => row.original.status, meta: { width: 100 } },
        ];
        const { container } = render(<DataTable data={data} columns={columns} getRowId={(r) => r.id} fixedHeader />);
        const spanning = container.querySelector('tbody td[colspan="2"]') as HTMLElement;
        expect(spanning).toBeTruthy();
        expect(spanning.style.width).toBe('');
        const normal = [...container.querySelectorAll('tbody td')].find((td) => td.textContent === 'Alpha') as HTMLElement;
        expect(normal.style.width).toBe('160px');
    });

    it('默认仍把表头与内容放在同一张表', () => {
        const { container } = render(<DataTable data={rows} columns={baseColumns} getRowId={(r) => r.id} />);
        expect(container.querySelector('[data-dt-fixed-header]')).toBeNull();
        expect(container.querySelectorAll('table').length).toBe(1);
    });

    it('renders headers and row data', () => {
        const { container } = render(<DataTable data={rows} columns={baseColumns} getRowId={(r) => r.id} />);
        expect(screen.getByText('名称')).toBeTruthy();
        expect(screen.getByText('状态')).toBeTruthy();
        expect(screen.getByText('Alpha')).toBeTruthy();
        expect(screen.getByText('Beta')).toBeTruthy();
        expect(container.querySelector('thead th')?.className).toContain('h-[32px]');
        expect(container.querySelector('thead th')?.className).toContain('min-h-[32px]');
        expect(container.querySelector('table')?.className).toContain('[&_thead>tr>th:first-child]:rounded-l-[99px]');
        expect(container.querySelector('table')?.className).toContain('[&_thead>tr>th:last-child]:rounded-r-[99px]');
        expect(container.querySelector('thead th')?.className).toContain('pl-2');
        expect(container.querySelector('thead th')?.className).toContain('pr-2');
        expect(container.querySelector('tbody td')?.className).toContain('h-[40px]');
        expect(container.querySelector('tbody td')?.className).toContain('min-h-[40px]');
        expect(container.querySelector('tbody td')?.className).toContain('pl-2');
        expect(container.querySelector('tbody td')?.className).toContain('pr-2');
        expect(container.querySelector('tbody td')?.className).toContain('font-normal');
    });

    it('shows empty state when no data', () => {
        const { container } = render(
            <DataTable
                data={[]}
                columns={baseColumns}
                empty="暂无空间"
                emptyCellClassName="!p-0"
                emptyContentClassName="!pt-[120px]"
            />,
        );
        expect(screen.getByText('暂无空间')).toBeTruthy();
        expect(container.querySelector('tbody td')?.className).toContain('!p-0');
        expect(container.querySelector('tbody td > div')?.className).toContain('!pt-[120px]');
    });

    it('merges custom className onto empty state td', () => {
        const { container } = render(<DataTable data={[]} columns={baseColumns} empty="暂无空间" emptyCellClassName="empty-td-custom" />);
        expect(container.querySelector('tbody td')?.className).toContain('empty-td-custom');
        expect(container.querySelector('tbody td')?.className).toContain('py-12');
    });

    it('marks empty and loading placeholder rows as non-interactive', () => {
        const { container, rerender } = render(<DataTable data={[]} columns={baseColumns} empty="暂无空间" />);
        expect(container.querySelector('tbody tr')?.getAttribute('data-dt-empty-row')).toBe('true');
        expect(container.querySelector('tbody tr')?.className.includes('pointer-events-none')).toBe(true);

        rerender(<DataTable data={[]} columns={baseColumns} loading />);
        expect(container.querySelector('tbody tr')?.getAttribute('data-dt-loading-row')).toBe('true');
        expect(container.querySelector('tbody tr')?.className.includes('pointer-events-none')).toBe(true);
    });

    it('shows loading state when loading and empty data', () => {
        render(<DataTable data={[]} columns={baseColumns} loading />);
        expect(screen.getByText('加载中…')).toBeTruthy();
    });

    it('renders only the viewport window for opted-in large tables', () => {
        const manyRows = Array.from({ length: 100 }, (_, index) => ({
            id: String(index + 1),
            name: `Person ${index + 1}`,
            status: 'active',
        }));
        const { container } = render(
            <DataTable
                data={manyRows}
                columns={baseColumns}
                getRowId={(row) => row.id}
                virtualizeRows={{ estimatedRowHeight: 44, overscan: 2, threshold: 10 }}
            />,
        );

        expect(container.querySelectorAll('tbody tr[data-row-id]').length).toBeLessThan(manyRows.length);
        expect(container.querySelector('[data-dt-virtual-spacer="bottom"]')).toBeTruthy();
    });

    it('keeps row-spanned tables fully rendered when virtualization is requested', () => {
        const manyRows = Array.from({ length: 100 }, (_, index) => ({
            id: String(index + 1),
            name: `Person ${index + 1}`,
            status: 'active',
        }));
        const spanningColumns = [
            createDataTableColumn<Row>({
                accessorKey: 'name',
                header: '名称',
                meta: { rowSpan: ({ row }) => row.index === 0 ? 2 : 1 },
            }),
        ];
        const { container } = render(
            <DataTable
                data={manyRows}
                columns={spanningColumns}
                getRowId={(row) => row.id}
                virtualizeRows={{ threshold: 10 }}
            />,
        );

        expect(container.querySelectorAll('tbody tr[data-row-id]')).toHaveLength(manyRows.length);
        expect(container.querySelector('[data-dt-virtual-spacer]')).toBeNull();
    });

    it('fires onRowClick and onCellClick with stopPropagation rules', () => {
        const rowClicks: string[] = [];
        const cellClicks: string[] = [];

        render(
            <DataTable
                data={rows}
                columns={baseColumns}
                getRowId={(r) => r.id}
                onRowClick={({ row }) => rowClicks.push(row.original.id)}
                onCellClick={({ cell, event }) => {
                    cellClicks.push(cell.column.id);
                    if (cell.column.id === 'status') {
                        event.stopPropagation();
                    }
                }}
            />,
        );

        fireEvent.click(screen.getByText('Alpha'));
        expect(cellClicks).toContain('name');
        expect(rowClicks).toEqual(['1']);

        rowClicks.length = 0;
        cellClicks.length = 0;
        fireEvent.click(screen.getByText('active'));
        expect(cellClicks).toEqual(['status']);
        expect(rowClicks).toEqual([]);
    });

    it('action column stopRowClick prevents row navigation', () => {
        const rowClicks: string[] = [];
        render(
            <DataTable
                data={rows}
                columns={baseColumns}
                getRowId={(r) => r.id}
                onRowClick={({ row }) => rowClicks.push(row.original.id)}
            />,
        );
        fireEvent.click(screen.getByTestId('edit-1'));
        expect(rowClicks).toEqual([]);
    });

    it('rowClassName function is applied', () => {
        const { container } = render(
            <DataTable
                data={rows}
                columns={baseColumns}
                getRowId={(r) => r.id}
                rowClassName={(row) =>
                    row.original.status === 'inactive' ? 'is-inactive' : undefined
                }
            />,
        );
        const trList = container.querySelectorAll('tbody tr');
        expect([...trList].some((tr) => tr.className.includes('is-inactive'))).toBe(true);
    });
    it('allows external cell classes to override default td height', () => {
        const overrideColumns = [
            createDataTableColumn<Row>({
                accessorKey: 'name',
                header: '名称',
                meta: {
                    cellClassName: '!h-[72px] !min-h-[72px]',
                },
            }),
        ];

        const { container } = render(
            <DataTable
                data={rows}
                columns={overrideColumns}
                getRowId={(r) => r.id}
            />,
        );

        expect(container.querySelector('tbody td')?.className).toContain('h-[40px]');
        expect(container.querySelector('tbody td')?.className).toContain('min-h-[40px]');
        expect(container.querySelector('tbody td')?.className).toContain('!h-[72px]');
        expect(container.querySelector('tbody td')?.className).toContain('!min-h-[72px]');
    });

    it('adds inner column borders through the table property', () => {
        const { container } = render(
            <DataTable
                data={rows}
                columns={baseColumns}
                getRowId={(row) => row.id}
                withColumnBorders
                hoverable={false}
            />,
        );

        expect(container.querySelector('thead th')?.className).toContain('border-r');
        expect(container.querySelector('tbody td')?.className).toContain('border-r');
        expect(container.querySelector('tbody td')?.className).not.toContain('group-hover:!bg-');
    });

    it('renders pagination when PaginationProps provided', () => {
        const pages: number[] = [];
        render(
            <DataTable
                data={rows}
                columns={baseColumns}
                pagination={{
                    total: 3,
                    value: 1,
                    onChange: (p) => pages.push(p),
                }}
            />,
        );
        expect(screen.getByTestId('gate-pagination')).toBeTruthy();
        fireEvent.click(screen.getByTestId('gate-pagination-next'));
        expect(pages).toEqual([2]);
    });

    it('expandable injects expand control and renders expanded content', () => {
        render(
            <DataTable
                data={rows}
                columns={baseColumns}
                getRowId={(r) => r.id}
                expandable={{
                    renderExpanded: (row) => (
                        <div data-testid={`exp-${row.original.id}`}>详情</div>
                    ),
                }}
            />,
        );

        const expandButtons = screen.getAllByLabelText('展开');
        fireEvent.click(expandButtons[0]!);
        expect(screen.getByTestId('exp-1').textContent).toBe('详情');
    });

    it('expandable can leave the expand control to a business column', () => {
        render(
            <DataTable
                data={rows}
                columns={[
                    {
                        id: 'name',
                        header: '名称',
                        cell: ({ row }) => <button type="button" onClick={() => row.toggleExpanded()}>{`切换 ${row.original.id}`}</button>,
                    },
                ]}
                getRowId={(r) => r.id}
                expandable={{
                    hideExpandColumn: true,
                    renderExpanded: (row) => <div data-testid={`exp-${row.original.id}`}>详情</div>,
                }}
            />,
        );

        expect(screen.queryByLabelText('展开')).toBeNull();
        expect(screen.getAllByRole('columnheader')).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '切换 1' }));
        expect(screen.getByTestId('exp-1').textContent).toBe('详情');
    });

    it('toolbar slot renders above table', () => {
        render(
            <DataTable
                data={rows}
                columns={baseColumns}
                toolbar={<div data-testid="tb">工具区</div>}
            />,
        );
        expect(screen.getByTestId('tb')).toBeTruthy();
    });

    it('footer replaces default pagination area when provided alone', () => {
        render(
            <DataTable
                data={rows}
                columns={baseColumns}
                footer={<div data-testid="ft">自定义底栏</div>}
            />,
        );
        expect(screen.getByTestId('ft')).toBeTruthy();
        expect(screen.queryByTestId('gate-pagination')).toBeNull();
    });
});
