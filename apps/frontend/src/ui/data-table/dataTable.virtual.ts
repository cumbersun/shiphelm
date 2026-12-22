export type VirtualRowWindow = {
    start: number;
    end: number;
    top: number;
    bottom: number;
    totalHeight: number;
};

/** Calculate a variable-height row window, using estimates until rows are measured. */
export function getVirtualRowWindow(
    rowIds: readonly string[],
    measuredHeights: ReadonlyMap<string, number>,
    scrollTop: number,
    viewportHeight: number,
    estimatedRowHeight: number,
    overscan: number,
): VirtualRowWindow {
    if (rowIds.length === 0) {
        return { start: 0, end: 0, top: 0, bottom: 0, totalHeight: 0 };
    }

    const estimate = Number.isFinite(estimatedRowHeight) && estimatedRowHeight > 0
        ? estimatedRowHeight
        : 44;
    const buffer = Number.isFinite(overscan) ? Math.max(0, Math.floor(overscan)) : 6;
    const offsets = new Array<number>(rowIds.length + 1);
    offsets[0] = 0;
    for (let index = 0; index < rowIds.length; index += 1) {
        const measured = measuredHeights.get(rowIds[index]!);
        const height = Number.isFinite(measured) && measured! > 0 ? measured! : estimate;
        offsets[index + 1] = offsets[index]! + height;
    }

    const findIndexAtOffset = (offset: number) => {
        const target = Math.max(0, offset);
        let low = 0;
        let high = rowIds.length;
        while (low < high) {
            const middle = Math.floor((low + high) / 2);
            if (offsets[middle + 1]! <= target) low = middle + 1;
            else high = middle;
        }
        return Math.min(low, rowIds.length - 1);
    };

    const firstVisible = findIndexAtOffset(scrollTop);
    const lastVisible = findIndexAtOffset(scrollTop + Math.max(0, viewportHeight));
    const start = Math.max(0, firstVisible - buffer);
    const end = Math.min(rowIds.length, lastVisible + buffer + 1);
    const totalHeight = offsets[rowIds.length]!;

    return {
        start,
        end,
        top: offsets[start]!,
        bottom: totalHeight - offsets[end]!,
        totalHeight,
    };
}
