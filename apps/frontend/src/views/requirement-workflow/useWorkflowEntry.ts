import { useLayoutEffect, useRef } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { showNotification } from '@gate/gate-ui';
import { request } from '@/utils/request';
import { taskWorkflowKey, type TaskWorkflow } from './runtimeApi';
import { workflowAccessReason } from './workflowAccess';

/** A pending entry belongs to the visible requirement, never to a later page. */
export function useWorkflowEntry(scopeKey = '', active = true) {
    const client = useQueryClient();
    const pending = useRef<AbortController>();
    const mounted = useRef(false);
    useLayoutEffect(() => {
        mounted.current = active;
        return () => {
            mounted.current = false;
            pending.current?.abort();
            pending.current = undefined;
        };
    }, [scopeKey, active]);
    return async (taskId: string | undefined, open: () => void, systemReview = false) => {
        if (!mounted.current || pending.current) return;
        if (!taskId || systemReview) { open(); return; }
        const controller = new AbortController();
        pending.current = controller;
        const isCurrent = () => mounted.current && pending.current === controller && !controller.signal.aborted;
        try {
            const { data } = await request.get<TaskWorkflow>(`/api/work-items/${taskId}/workflow`, { skipErrorToast: true, signal: controller.signal });
            // Cancellation can race with a response, so also guard all side effects.
            if (!isCurrent()) return;
            client.setQueryData(taskWorkflowKey(taskId), data);
            const reason = workflowAccessReason(data);
            if (reason) { showNotification({ type: 'warning', message: reason }); return; }
            open();
        } catch (error) {
            if (isCurrent()) showNotification({ type: 'error', message: error instanceof Error ? error.message : '任务访问检查失败，请重试' });
        } finally {
            if (pending.current === controller) pending.current = undefined;
        }
    };
}
