import { create } from 'zustand';

function getAgentEntryPreferenceStorageKey(userId: string): string {
    return `codrive.agent.entry.enabled.${userId}`;
}

function readStoredEnabled(userId: string | null): boolean {
    if (!userId || typeof localStorage === 'undefined') return true;
    try {
        const stored = localStorage.getItem(
            getAgentEntryPreferenceStorageKey(userId),
        );
        return stored == null ? true : stored !== 'false';
    } catch {
        return true;
    }
}

function writeStoredEnabled(userId: string | null, enabled: boolean): void {
    if (!userId || typeof localStorage === 'undefined') return;
    try {
        localStorage.setItem(
            getAgentEntryPreferenceStorageKey(userId),
            enabled ? 'true' : 'false',
        );
    } catch {
        /* private mode / quota: keep the in-memory preference */
    }
}

interface AgentEntryPreferenceState {
    userId: string | null;
    enabled: boolean;
    bindUser: (userId: string | null) => void;
    setEnabled: (enabled: boolean) => void;
}

export const useAgentEntryPreferenceStore = create<AgentEntryPreferenceState>(
    (set, get) => ({
        userId: null,
        enabled: true,
        bindUser: (userId) => {
            set({ userId, enabled: readStoredEnabled(userId) });
        },
        setEnabled: (enabled) => {
            const { userId } = get();
            set({ enabled });
            writeStoredEnabled(userId, enabled);
        },
    }),
);

export function useAgentEntryEnabledForCurrentClient(): boolean {
    return useAgentEntryPreferenceStore((state) => state.enabled);
}
