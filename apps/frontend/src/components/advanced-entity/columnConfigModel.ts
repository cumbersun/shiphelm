export function moveColumnOrder(order: string[], activeKey: string, targetKey: string): string[] {
    const activeIndex = order.indexOf(activeKey);
    const targetIndex = order.indexOf(targetKey);
    if (activeIndex < 0 || targetIndex < 0 || activeIndex === targetIndex) return order;

    const next = [...order];
    const [moved] = next.splice(activeIndex, 1);
    next.splice(targetIndex, 0, moved);
    return next;
}


import type { EntityColumnConfig, EntityColumnDef } from './advancedEntityTypes';

/** Missing pins are legacy defaults; an empty array is an explicit unpin-all. */
export function resolveColumnPins<Row>(layout: EntityColumnConfig, columns: EntityColumnDef<Row>[]) {
    const requested = layout.fixedLeft ?? columns.filter((column) => column.fixed === 'left').map((column) => column.key);
    return layout.order.filter((key) => layout.visible.includes(key) && requested.includes(key));
}

export function orderPinnedColumns(order: string[], pins: string[]) {
    const fixed = new Set(pins);
    return [...order.filter((key) => fixed.has(key)), ...order.filter((key) => !fixed.has(key))];
}

export function columnPinningPaused(viewportWidth: number, tableWidth: number, fixedWidth: number) {
    return fixedWidth > 0 && (viewportWidth <= 600 || (tableWidth > 0 && tableWidth - fixedWidth < 240));
}
