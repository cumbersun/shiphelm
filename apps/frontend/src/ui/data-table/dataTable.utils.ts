import type { CSSProperties } from 'react';

export function cn(...parts: Array<string | undefined | null | false>): string {
    return parts.filter(Boolean).join(' ');
}

export function toCssSize(value: number | string | undefined): string | undefined {
    if (value === undefined) return undefined;
    return typeof value === 'number' ? `${value}px` : value;
}

export function buildWidthStyle(meta?: {
    width?: number | string;
    minWidth?: number;
    maxWidth?: number;
}): CSSProperties | undefined {
    if (!meta) return undefined;
    const style: CSSProperties = {};
    if (meta.width !== undefined) {
        style.width = toCssSize(meta.width);
        style.minWidth = toCssSize(meta.width);
    }
    if (meta.minWidth !== undefined) {
        style.minWidth = `${meta.minWidth}px`;
    }
    if (meta.maxWidth !== undefined) {
        style.maxWidth = `${meta.maxWidth}px`;
    }
    return Object.keys(style).length > 0 ? style : undefined;
}

export function parseWidthPx(width: number | string | undefined, fallback = 120): number {
    if (typeof width === 'number' && Number.isFinite(width)) return width;
    if (typeof width === 'string') {
        const trimmed = width.trim();
        if (trimmed.endsWith('px')) {
            const n = Number.parseFloat(trimmed.slice(0, -2));
            if (Number.isFinite(n)) return n;
        }
        const n = Number.parseFloat(trimmed);
        if (Number.isFinite(n)) return n;
    }
    return fallback;
}

export function spanCellKey(rowIndex: number, columnId: string): `${number}:${string}` {
    return `${rowIndex}:${columnId}`;
}
