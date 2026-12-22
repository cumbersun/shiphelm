// Relative to the busiest cell in this plot. Zero has no activity tint.
export function chartDensity(count: number, peak: number) {
    if (!count) return 'zero';
    if (count <= peak / 3) return 'low';
    return count <= 2 * peak / 3 ? 'medium' : 'high';
}

export function densityFill(tone: string, density: ReturnType<typeof chartDensity>) {
    if (density === 'zero') return 'var(--color-bg-secondary)';
    const suffix = { low: '-weak', medium: '-secondary', high: '' }[density];
    return `var(--stat-${tone}${suffix})`;
}
