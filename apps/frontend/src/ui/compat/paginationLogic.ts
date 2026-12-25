export type PaginationRangeItem = number | 'dots';

export interface BuildPaginationRangeInput {
    total: number;
    value: number;
    siblings?: number;
    boundaries?: number;
}

function range(start: number, end: number): number[] {
    if (end < start) return [];
    const length = end - start + 1;
    return Array.from({ length }, (_, index) => start + index);
}

/**
 * Clamps a 1-indexed page number into `[1, Math.max(1, Math.floor(total))]`.
 */
export function clampPage(page: number, total: number): number {
    const safeTotal = Number.isFinite(total) ? Math.max(1, Math.floor(total)) : 1;
    if (!Number.isFinite(page)) return 1;
    return Math.min(safeTotal, Math.max(1, Math.floor(page)));
}

/**
 * Builds the sequence of page numbers and `'dots'` placeholders for pagination controls.
 * Collapses single-page gaps into concrete numbers rather than rendering an ellipsis.
 */
export function buildPaginationRange({
    total,
    value,
    siblings = 1,
    boundaries = 1,
}: BuildPaginationRangeInput): PaginationRangeItem[] {
    const safeTotal = Number.isFinite(total) ? Math.max(0, Math.floor(total)) : 0;
    if (safeTotal <= 0) return [];

    const safeSiblings = Math.max(0, Math.floor(siblings));
    const safeBoundaries = Math.max(0, Math.floor(boundaries));
    const active = clampPage(value, safeTotal);

    const totalPageNumbers = safeSiblings * 2 + 3 + safeBoundaries * 2;
    if (totalPageNumbers >= safeTotal) {
        return range(1, safeTotal);
    }

    const leftSiblingIndex = Math.max(active - safeSiblings, safeBoundaries);
    const rightSiblingIndex = Math.min(active + safeSiblings, safeTotal - safeBoundaries);

    const shouldShowLeftDots = leftSiblingIndex > safeBoundaries + 2;
    const shouldShowRightDots = rightSiblingIndex < safeTotal - (safeBoundaries + 1);

    if (!shouldShowLeftDots && shouldShowRightDots) {
        const leftItemCount = safeSiblings * 2 + safeBoundaries + 2;
        return [
            ...range(1, leftItemCount),
            'dots',
            ...range(safeTotal - (safeBoundaries - 1), safeTotal),
        ];
    }

    if (shouldShowLeftDots && !shouldShowRightDots) {
        const rightItemCount = safeBoundaries + 1 + 2 * safeSiblings;
        return [
            ...range(1, safeBoundaries),
            'dots',
            ...range(safeTotal - rightItemCount, safeTotal),
        ];
    }

    return [
        ...range(1, safeBoundaries),
        'dots',
        ...range(leftSiblingIndex, rightSiblingIndex),
        'dots',
        ...range(safeTotal - safeBoundaries + 1, safeTotal),
    ];
}
