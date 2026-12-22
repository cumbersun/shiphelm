import { verticalCompactor, type Layout } from '@dnd-grid/react';
import { chartDefinitions, type Card, type Period } from './demoCharts';

// Keep the 44px row pitch used by saved board coordinates.
export const gridSizing = { cols: 12, rowHeight: 28, gap: 16 };
export const singleColumnWidth = 600;

export function compactBoard(cards: Card[]) {
    return verticalCompactor.compact(
        cards.map(({ id, x, y, w, h }) => ({ id, x, y, w, h, minW: 4, minH: 6, maxH: 24 })),
        gridSizing.cols,
    );
}

export function appendCards(cards: Card[], additions: Card[]): Card[] {
    const occupied = [...compactBoard(cards)];
    const placed = additions.map((card) => {
        // The first available row starts at the top or at an existing card’s bottom edge.
        const rows = [...new Set([0, ...occupied.map((item) => item.y + item.h)])].sort((a, b) => a - b);
        for (const y of rows) {
            for (let x = 0; x <= gridSizing.cols - card.w; x++) {
                if (occupied.some((item) => x < item.x + item.w && item.x < x + card.w
                    && y < item.y + item.h && item.y < y + card.h)) continue;
                const positioned = { ...card, x, y };
                occupied.push(positioned);
                return positioned;
            }
        }
        throw new Error('图表宽度超过看板列数');
    });
    return [...cards, ...placed];
}

export function readingOrder(cards: Card[], layout: Layout) {
    const positions = new Map(layout.map((p) => [p.id, p]));
    return [...cards].sort((a, b) => {
        const left = positions.get(a.id)!;
        const right = positions.get(b.id)!;
        return left.y - right.y || left.x - right.x;
    });
}

export function autoLayout(cards: Card[], period: Period, width: number): Card[] {
    if (!cards.length || width <= 0) return cards;
    const { cols, gap, rowHeight } = gridSizing;
    const pitch = (width + gap) / cols;
    const placed = new Map<string, Card>();
    let row: { card: Card; columns: number; plotHeight: number; titleWidth: number }[] = [];
    let used = 0;
    let y = 0;

    // Fill each row before starting the next. Equal row heights prevent vertical
    // compaction from lifting a later, shorter chart ahead of its neighbour.
    function finishRow() {
        let x = 0;
        let preferred = 0;
        let height = 6;
        const rowCards = row.map(({ card, columns, plotHeight, titleWidth }) => {
            preferred += columns;
            const right = Math.round((cols * preferred) / used);
            const w = right - x;
            const cardWidth = pitch * w - gap;
            const titleLines = Math.ceil(titleWidth / Math.max(1, cardWidth - 90));
            const headerHeight = 120 + (titleLines - 1) * 20 + (cardWidth < 380 ? 32 : 0);
            height = Math.max(height, Math.min(24, Math.ceil((headerHeight + plotHeight + gap) / (rowHeight + gap))));
            const positioned = { ...card, x, y, w };
            x = right;
            return positioned;
        });
        for (const card of rowCards) placed.set(card.id, { ...card, h: height });
        y += height;
        row = [];
        used = 0;
    }

    const dimensions: Partial<Record<Card['kind'], [number, number]>> = {
        status: [260, 108],
        trend: [100 + period * 32, 168],
        priority: [330, 144],
        heatmap: [322, 24 + Math.ceil(period / 7) * 50],
        progress: [300, 148],
        releasePlan: [480, 230],
        assignment: [300, 150],
        backlog: [420, 220],
        bugOwners: [420, 190],
        bugRequirements: [420, 180],
        cycle: [400, 170],
        discovery: [440, 200],
    };
    for (const card of readingOrder(cards, compactBoard(cards))) {
        const titleWidth = Array.from(card.title || chartDefinitions[card.kind].title).length * 14;
        const [plotWidth, plotHeight] = dimensions[card.kind] ?? [440, 220];
        const targetWidth = Math.max(plotWidth, Math.min(titleWidth + 90, 420));
        const columns =
            width < singleColumnWidth ? cols : Math.min(cols, Math.max(4, Math.ceil((targetWidth + gap) / pitch)));
        if (used + columns > cols) finishRow();
        row.push({ card, columns, plotHeight, titleWidth });
        used += columns;
    }
    finishRow();
    return cards.map((card) => placed.get(card.id)!);
}
