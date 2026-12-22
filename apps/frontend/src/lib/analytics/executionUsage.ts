import { createContext, useContext } from 'react';
import { useUsageExposure } from './usage';

export const ExecutionSurface = createContext('task_detail');
export function useExecutionEntry(entry: string, id: string | undefined, open: boolean, override?: string) {
    const context = useContext(ExecutionSurface);
    const params = { entry, surface: override ?? context, placement: 'header' };
    useUsageExposure('exec_entry_view', id, params);
    useUsageExposure('exec_entry_use', open ? id : undefined, params);
    return params;
}
