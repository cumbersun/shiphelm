import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { reportCollectRequest } from './index';
import { WORKBENCH_EVENTS } from './events/workbench';

type WorkbenchEvent = typeof WORKBENCH_EVENTS[keyof typeof WORKBENCH_EVENTS];
const ACTIONS: Record<WorkbenchEvent, string> = {
    codrive_board_expose: 'expose',
    codrive_tab_switch: 'switch',
    codrive_message_item_click: 'click',
    codrive_filter_select: 'select',
    codrive_card_click: 'click',
    codrive_requirement_title_click: 'click',
    codrive_detail_open: 'open',
    codrive_abee_open: 'open',
    codrive_abee_feedback: 'feedback',
    codrive_abee_comment_send_result: 'send_success',
    codrive_schedule_update_result: 'update_success',
    codrive_card_drag_start: 'drag_start',
    codrive_card_drag_drop_result: 'drop_success',
};

/** The required workbench envelope is owned here, not by individual call sites. */
export function reportWorkbenchEvent(event: WorkbenchEvent, params: Record<string, unknown> = {}): void {
    const roles = useCurrentUserStore.getState().user?.roles ?? [];
    reportCollectRequest(event, {
        ...params,
        event, page: 'workbench', module: 'codrive_workbench', action: ACTIONS[event],
        role: [...roles].sort().join(',') || 'unknown', ts: Date.now(),
    });
}

/** Shared Abee/activity controls only belong to this funnel when opened from the workbench. */
export function reportWorkbenchContextEvent(event: WorkbenchEvent, params: Record<string, unknown>): void {
    if (window.location.pathname === '/') reportWorkbenchEvent(event, params);
}
