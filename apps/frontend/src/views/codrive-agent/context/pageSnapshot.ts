import { useContext, useLayoutEffect } from 'react';
import { UNSAFE_LocationContext } from 'react-router-dom';
import { create } from 'zustand';

export interface PageSnapshot {
    viewId?: string;
    workItem?: { id: string; requirementId: string; title: string } | null;
    read?: import('./pageRead').PageRead;
    object?: { type: 'bug' | 'iteration'; id: string; title?: string };
    filters?: Record<string, unknown>;
    selection?: { caseId?: string; reviewId?: string };
    viewEntity?: 'tasks' | 'projects' | 'requirements' | 'bugs' | 'feedbacks';
}
interface MountedSnapshot { key: string; snapshot: PageSnapshot }
const useSnapshotStore = create<{ mounted: MountedSnapshot[] }>(() => ({ mounted: [] }));

function useLocationKey() {
    const location = useContext(UNSAFE_LocationContext)?.location;
    return location && JSON.stringify([location.key, location.pathname, location.search]);
}

/** An embedded list outside a router has no associated Abee page. */
export function usePublishPageSnapshot(snapshot: PageSnapshot, enabled = true) {
    const key = useLocationKey();
    const serialized = JSON.stringify(snapshot);
    useLayoutEffect(() => {
        if (!key || !enabled) return;
        const entry = { key, snapshot: JSON.parse(serialized) as PageSnapshot };
        useSnapshotStore.setState(state => ({ mounted: [...state.mounted, entry] }));
        return () => useSnapshotStore.setState(state => ({ mounted: state.mounted.filter(item => item !== entry) }));
    }, [key, serialized, enabled]);
}

export function useCurrentPageSnapshot() {
    const key = useLocationKey();
    return useSnapshotStore(state => {
        const entries = state.mounted.filter(entry => entry.key === key);
        return (entries.find(entry => entry.snapshot.object) ?? entries[entries.length - 1])?.snapshot;
    });
}
