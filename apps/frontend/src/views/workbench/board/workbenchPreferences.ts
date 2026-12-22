import { useState } from 'react';

export interface WorkbenchPreferences {
    currentStageOnly: boolean;
    showCompleted: boolean;
    showAllTasks: boolean;
}
export const DEFAULT_WORKBENCH_PREFERENCES: WorkbenchPreferences = { currentStageOnly: false, showCompleted: true, showAllTasks: false };
export const workbenchPreferencesKey = (userId: string) => `workbench:display-preferences:v1:${userId}`;
export function readWorkbenchPreferences(userId?: string): WorkbenchPreferences {
    if (userId) {
        try {
            const value = JSON.parse(localStorage.getItem(workbenchPreferencesKey(userId)) || 'null');
            return { currentStageOnly: value?.currentStageOnly === true, showCompleted: value?.showCompleted !== false, showAllTasks: value?.showAllTasks === true };
        } catch { /* Storage may be disabled or contain an older value. */ }
    }
    return { ...DEFAULT_WORKBENCH_PREFERENCES };
}

export function useWorkbenchPreferences(userId?: string) {
    const [stored, setStored] = useState(() => ({ userId, value: readWorkbenchPreferences(userId) }));
    // Never apply the previous account's preferences while identity is changing.
    const value = stored.userId === userId ? stored.value : readWorkbenchPreferences(userId);
    const update = (next: WorkbenchPreferences) => {
        setStored({ userId, value: next });
        if (userId) {
            try { localStorage.setItem(workbenchPreferencesKey(userId), JSON.stringify(next)); } catch { /* Keep the in-memory preference. */ }
        }
    };
    return [value, update] as const;
}
