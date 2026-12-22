import type { CSSProperties } from 'react';

/** 度量页图表配色：复用 Codrive V5 图表色板，与发布看板保持一致。 */
export const METRICS_CHART_COLORS = {
    primary: 'var(--codrive-v5-release-chart-1)',
    secondary: 'var(--codrive-v5-release-chart-2)',
    highlight: 'var(--codrive-v5-release-chart-3)',
    alert: 'var(--codrive-v5-release-chart-4)',
    accent: 'var(--codrive-v5-release-chart-7)',
    grid: 'var(--color-line-divider-strong)',
} as const;

export const METRICS_CHART_TICK = { fontSize: 11, fill: 'var(--color-text-text-secondary)' };

export const METRICS_CHART_TOOLTIP_STYLE: CSSProperties = {
    padding: '8px 10px',
    border: '1px solid var(--color-line-border-strong)',
    borderRadius: 8,
    background: 'var(--color-bg-primary)',
    color: 'var(--color-text-text-primary)',
    fontSize: 12,
    boxShadow: '0 4px 16px color-mix(in srgb, var(--color-text-text-primary) 12%, transparent)',
};
