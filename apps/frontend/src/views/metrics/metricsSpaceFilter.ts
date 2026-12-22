export const METRICS_TEST_SPACE_ID = '96db050c-e893-4e76-89d2-41554ed2da69';

export function normalizeMetricsSpaceId(spaceId?: string | null): string | undefined {
    const normalized = spaceId?.trim();
    if (!normalized || normalized === METRICS_TEST_SPACE_ID) return undefined;
    return normalized;
}

export function filterMetricsSpaceOptions<T extends { id: string }>(spaces: T[]): T[] {
    return spaces.filter((space) => space.id !== METRICS_TEST_SPACE_ID);
}
