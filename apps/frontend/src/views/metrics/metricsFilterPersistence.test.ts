import { DEFAULT_DELIVERY_OUTLIER_CONFIG } from './metricsOutlierRules';
import assert from 'node:assert/strict';
import test from 'node:test';
import { readMetricsFilterSearchState, readMetricsFilterStorage, writeMetricsFilterSearchState, writeMetricsFilterStorage } from './metricsFilterPersistence.ts';

test('restores persisted metrics filters from the URL', () => {
    const state = readMetricsFilterSearchState(new URLSearchParams('spaceId=space-1&businessId=biz-1&requirementStatus=all&excludeDeliveryOutliers=false&from=2026-09-01&to=2026-09-30'));
    assert.deepEqual(state, {
        ...DEFAULT_DELIVERY_OUTLIER_CONFIG,
        spaceId: 'space-1',
        businessId: 'biz-1',
        requirementStatus: 'all',
        excludeDeliveryOutliers: false,
        from: '2026-09-01',
        to: '2026-09-30',
    });
});

test('writes metrics filters without dropping unrelated URL parameters', () => {
    const next = writeMetricsFilterSearchState(new URLSearchParams('tab=metrics'), {
        ...DEFAULT_DELIVERY_OUTLIER_CONFIG,
        spaceId: 'space-1',
        businessId: 'biz-1',
        requirementStatus: 'completed',
        excludeDeliveryOutliers: true,
        from: '2026-09-01',
        to: '2026-09-30',
    });
    assert.equal(next.get('tab'), 'metrics');
    assert.equal(next.get('spaceId'), 'space-1');
    assert.equal(next.get('excludeDeliveryOutliers'), 'true');
    assert.equal(next.get('from'), '2026-09-01');
});

test('round-trips metrics filters through local storage', () => {
    const values = new Map<string, string>();
    const storage = {
        getItem: (key: string) => values.get(key) ?? null,
        setItem: (key: string, value: string) => { values.set(key, value); },
        removeItem: () => undefined,
        clear: () => undefined,
        key: () => null,
        length: 0,
    } as unknown as Storage;
    const state = {
        ...DEFAULT_DELIVERY_OUTLIER_CONFIG,
        spaceId: 'space-1',
        businessId: 'biz-1',
        requirementStatus: 'completed' as const,
        excludeDeliveryOutliers: true,
        from: '2026-09-01',
        to: '2026-09-30',
    };
    writeMetricsFilterStorage(state, storage);
    assert.deepEqual(readMetricsFilterStorage(storage), state);
});

test('custom outlier thresholds survive URL and storage round trips and validate restored ranges', () => {
    const state = readMetricsFilterSearchState(new URLSearchParams('deliveryCycleMinDays=0&deliveryCycleMaxDays=40&deliveryStageWaitMaxDays=12.5'));
    assert.equal(state.deliveryCycleMinDays, 0);
    assert.equal(state.deliveryCycleMaxDays, 40);
    assert.equal(state.deliveryStageWaitMaxDays, 12.5);
    assert.deepEqual(readMetricsFilterSearchState(writeMetricsFilterSearchState(new URLSearchParams(), state)), state);
    const values = new Map<string, string>();
    const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => values.set(key, value) } as unknown as Storage;
    writeMetricsFilterStorage(state, storage);
    assert.deepEqual(readMetricsFilterStorage(storage), state);
    for (const query of ['deliveryCycleMinDays=NaN', 'deliveryCycleMinDays=40&deliveryCycleMaxDays=10', 'deliveryCycleMaxDays=Infinity']) {
        assert.equal(readMetricsFilterSearchState(new URLSearchParams(query)).deliveryCycleMaxDays, 31);
    }
});
