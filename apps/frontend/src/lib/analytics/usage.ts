import { useEffect, useRef } from 'react';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { reportCollectRequest } from './index';
import type { AnalyticsParams } from './client';

export const usageId = createRuntimeUuid;
export function trackUsage(name: string, params: AnalyticsParams = {}) {
    reportCollectRequest('codrive_' + name, params);
}

/** Count a mounted, eligible control once per identity; wait for a foreground tab. */
export function useUsageExposure(name: string, key: string | undefined, params: AnalyticsParams, sharedLast?: { current: string | undefined }) {
    const mountedLast = useRef<string>();
    const last = sharedLast ?? mountedLast;
    const latest = useRef(params);
    latest.current = params;
    useEffect(() => {
        if (!key) { last.current = undefined; return; }
        const report = () => {
            if (document.visibilityState === 'hidden' || last.current === key) return;
            last.current = key;
            trackUsage(name, latest.current);
        };
        report();
        if (last.current === key) return;
        document.addEventListener('visibilitychange', report);
        return () => document.removeEventListener('visibilitychange', report);
    }, [key, name, last]);
}
