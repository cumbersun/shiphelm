import { create } from 'zustand';
import {
    getAgentFloatingOverlaySizeStorageKey,
    parseAgentFloatingOverlaySize,
    serializeAgentFloatingOverlaySize,
} from '../agentFloatingOverlaySize';
import {
    FLOATING_AGENT_DEFAULT_OVERLAY_SIZE,
    type FloatingAgentSize,
} from '../floatingAgentPosition';

function defaultSize(): FloatingAgentSize {
    return { ...FLOATING_AGENT_DEFAULT_OVERLAY_SIZE };
}

function readStoredSize(userId: string): FloatingAgentSize | null {
    if (typeof localStorage === 'undefined') return null;
    try {
        return parseAgentFloatingOverlaySize(
            localStorage.getItem(
                getAgentFloatingOverlaySizeStorageKey(userId),
            ),
        );
    } catch {
        return null;
    }
}

function writeStoredSize(userId: string, size: FloatingAgentSize): void {
    if (typeof localStorage === 'undefined') return;
    try {
        localStorage.setItem(
            getAgentFloatingOverlaySizeStorageKey(userId),
            serializeAgentFloatingOverlaySize(size),
        );
    } catch {
        /* private mode / quota: keep the in-memory preferred size */
    }
}

interface AgentFloatingOverlaySizeState {
    preferredSize: FloatingAgentSize;
    userId: string | null;
    bindUser: (userId: string | null) => void;
    setPreferredSize: (size: FloatingAgentSize) => void;
    persistSize: (size: FloatingAgentSize) => void;
    resetSize: () => void;
}

export const useAgentFloatingOverlaySizeStore =
    create<AgentFloatingOverlaySizeState>((set, get) => ({
        preferredSize: defaultSize(),
        userId: null,
        bindUser: (userId) => {
            if (!userId) {
                set({ userId: null, preferredSize: defaultSize() });
                return;
            }
            set({
                userId,
                preferredSize: readStoredSize(userId) ?? defaultSize(),
            });
        },
        setPreferredSize: (preferredSize) => set({ preferredSize }),
        persistSize: (preferredSize) => {
            const { userId } = get();
            set({ preferredSize });
            if (userId) writeStoredSize(userId, preferredSize);
        },
        resetSize: () => {
            const { userId } = get();
            const preferredSize = defaultSize();
            set({ preferredSize });
            if (userId) writeStoredSize(userId, preferredSize);
        },
    }));
