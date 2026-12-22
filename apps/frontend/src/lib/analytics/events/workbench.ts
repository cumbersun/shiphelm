export const WORKBENCH_EVENTS = {
    BOARD_EXPOSE: 'codrive_board_expose',
    TAB_SWITCH: 'codrive_tab_switch',
    MESSAGE_ITEM_CLICK: 'codrive_message_item_click',
    FILTER_SELECT: 'codrive_filter_select',
    CARD_CLICK: 'codrive_card_click',
    REQUIREMENT_TITLE_CLICK: 'codrive_requirement_title_click',
    DETAIL_OPEN: 'codrive_detail_open',
    ABEE_OPEN: 'codrive_abee_open',
    ABEE_FEEDBACK: 'codrive_abee_feedback',
    ABEE_COMMENT_SEND_RESULT: 'codrive_abee_comment_send_result',
    SCHEDULE_UPDATE_RESULT: 'codrive_schedule_update_result',
    CARD_DRAG_START: 'codrive_card_drag_start',
    CARD_DRAG_DROP_RESULT: 'codrive_card_drag_drop_result',
} as const;

export const WORKBENCH_LANES = ['pending', 'in_progress', 'pending_review', 'completed'] as const;

/** Only the explicitly requested workbench object/title fields bypass scalar filtering. */
export function workbenchStructuredParams(event: string, params: Record<string, unknown>): Record<string, unknown> {
    if (event === WORKBENCH_EVENTS.BOARD_EXPOSE && params.lane_counts && typeof params.lane_counts === 'object' && !Array.isArray(params.lane_counts)) {
        const counts = params.lane_counts as Record<string, unknown>;
        return { lane_counts: Object.fromEntries(WORKBENCH_LANES.map(lane => [lane,
            typeof counts[lane] === 'number' && Number.isSafeInteger(counts[lane]) && (counts[lane] as number) >= 0 ? counts[lane] : 0,
        ])) };
    }
    if (event === WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK && typeof params.req_title === 'string' && !/Bearer\s/i.test(params.req_title)) {
        return { req_title: params.req_title.slice(0, 200) };
    }
    return {};
}
