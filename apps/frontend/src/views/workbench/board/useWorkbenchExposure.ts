import { useEffect, useRef, useState } from 'react';
import type { BoardResponse } from '@/api/workbenchApi';
import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { reportWorkbenchEvent } from '@/lib/analytics/workbench';

export function useWorkbenchExposure({ data, isFetching, isError, tab, filter }: {
    data: BoardResponse | undefined; isFetching: boolean; isError: boolean; tab: string; filter: string;
}) {
    const [visible, setVisible] = useState(() => document.visibilityState !== 'hidden');
    const state = useRef({ fetching: false, tab, visible, visit: 0, request: 0, last: '', awaitingTabRefresh: false });
    useEffect(() => {
        const update = () => setVisible(document.visibilityState !== 'hidden');
        document.addEventListener('visibilitychange', update);
        return () => document.removeEventListener('visibilitychange', update);
    }, []);
    useEffect(() => {
        const current = state.current;
        // The page refetches on returning from messages; wait for that request instead of exposing its stale cache first.
        if (tab === 'board' && current.tab !== 'board') current.awaitingTabRefresh = true;
        if (isFetching) {
            if (!current.fetching) current.request += 1;
            current.awaitingTabRefresh = false;
        }
        if ((tab === 'board' && current.tab !== 'board') || (visible && !current.visible)) current.visit += 1;
        Object.assign(current, { fetching: isFetching, tab, visible });
        if (!visible || tab !== 'board' || isFetching || isError || !data || current.awaitingTabRefresh) return;
        const key = `${filter}:${current.visit}:${current.request}`;
        if (current.last === key) return;
        current.last = key;
        reportWorkbenchEvent(WORKBENCH_EVENTS.BOARD_EXPOSE, {
            lane_counts: Object.fromEntries(data.columns.map(column => [column.status, column.count])),
            active_filter: filter,
        });
    }, [data, isFetching, isError, tab, filter, visible]);
}
