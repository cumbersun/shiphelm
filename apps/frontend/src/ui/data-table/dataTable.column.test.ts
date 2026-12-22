import { describe, expect, it } from 'vitest';
import { createActionColumn, createDataTableColumn } from './dataTable.column';

type Row = { id: string; name: string };

describe('dataTable.column', () => {
    it('createDataTableColumn sets accessorKey, header and meta defaults', () => {
        const col = createDataTableColumn<Row>({
            accessorKey: 'name',
            header: '名称',
            width: 200,
            sticky: 'left',
            ellipsis: true,
            align: 'center',
        });

        expect((col as { accessorKey?: string }).accessorKey).toBe('name');
        expect(col.header).toBe('名称');
        expect(col.id).toBe('name');
        expect(col.enableSorting).toBe(false);
        expect(col.meta?.width).toBe(200);
        expect(col.meta?.sticky).toBe('left');
        expect(col.meta?.ellipsis).toBe(true);
        expect(col.meta?.align).toBe('center');
    });

    it('createDataTableColumn supports accessorFn and custom id', () => {
        const col = createDataTableColumn<Row>({
            id: 'label',
            header: 'Label',
            accessorFn: (row) => row.name.toUpperCase(),
            cell: ({ getValue }) => String(getValue()),
        });

        expect(col.id).toBe('label');
        expect('accessorFn' in col && typeof col.accessorFn === 'function').toBe(true);
        expect(typeof col.cell).toBe('function');
    });

    it('createActionColumn defaults to right sticky and stopRowClick', () => {
        const col = createActionColumn<Row>({
            cell: () => '操作',
        });

        expect(col.id).toBe('actions');
        expect(col.header).toBe('操作');
        expect(col.meta?.sticky).toBe('right');
        expect(col.meta?.stopRowClick).toBe(true);
        expect(col.meta?.nowrap).toBe(true);
        expect(col.meta?.width).toBe(160);
    });

    it('createActionColumn allows header and sticky override', () => {
        const col = createActionColumn<Row>({
            header: '管理',
            sticky: 'left',
            width: 220,
            cell: () => null,
        });
        expect(col.header).toBe('管理');
        expect(col.meta?.sticky).toBe('left');
        expect(col.meta?.width).toBe(220);
    });
});
