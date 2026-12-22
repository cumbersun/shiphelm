/**
 * Codrive Agent 基础埋点（一期：console + 可选 window hook）
 * 禁止上传消息正文；维度对齐前端方案 §12。
 */
import { AGENT_ONBOARD_CAMPAIGN_ID } from '../constants/agentCopy';
import { getCodriveAgentRuntimeConfig } from '../featureFlag';

export type AgentTelemetryEventName =
    | 'agent_overlay_open'
    | 'agent_overlay_close'
    | 'agent_onboard_dismiss'
    | 'agent_bootstrap_ok'
    | 'agent_bootstrap_fail'
    | 'agent_stream_opened'
    | 'agent_stream_closed'
    | 'agent_stream_failed'
    | 'agent_stream_timeout'
    | 'agent_stream_aborted'
    | 'agent_confirm_shown'
    | 'agent_confirm_clicked'
    | 'agent_action_result'
    | 'agent_navigation_open'
    | 'agent_chip_clicked'
    | 'agent_message_sent'
    | 'agent_queue_enqueue'
    | 'agent_queue_flush'
    | 'agent_history_older_requested'
    | 'agent_history_older_loaded'
    | 'agent_history_older_failed'
    | 'agent_request_started'
    | 'agent_request_stream_opened'
    | 'agent_first_feedback'
    | 'agent_first_content'
    | 'agent_intent_clarification'
    | 'agent_intent_correction_submitted'
    | 'agent_confirm_submitted'
    | 'agent_confirm_resolved'
    | 'agent_task_checkpoint'
    | 'agent_task_closed';

export type AgentTelemetryProps = {
    entry?: string;
    turn_id?: string;
    open_id?: string;
    page_type?: string | null;
    page_context_id?: string | null;
    object_id?: string | null;
    run_id?: string | null;
    action_id?: string | null;
    ui_state?: string | null;
    error_code?: string | null;
    duration_ms?: number | null;
    trace_id?: string | null;
    route_key?: string | null;
    chip_key?: string | null;
    status?: string | null;
    request_id?: string | null;
    input_kind?: string | null;
    phase?: string | null;
    outcome?: string | null;
    checkpoint?: string | null;
    correction_type?: string | null;
    request_to_stream_ms?: number | null;
    first_feedback_ms?: number | null;
    first_content_ms?: number | null;
    end_to_end_ms?: number | null;
    confirmation_wait_ms?: number | null;
    confirm_to_result_ms?: number | null;
    event_count?: number | null;
    clarification_count?: number | null;
    missing_field_count?: number | null;
    candidate_count?: number | null;
    history_count?: number | null;
    has_action_result?: boolean | null;
    has_navigation?: boolean | null;
    /** 不传正文；仅长度等元信息 */
    text_len?: number | null;
};

type AgentAnalyticsHook = (
    event: AgentTelemetryEventName,
    props: Record<string, unknown>,
) => void;

declare global {
    interface Window {
        __CODRIVE_AGENT_ANALYTICS__?: AgentAnalyticsHook;
    }
}

function sanitize(props: AgentTelemetryProps): Record<string, unknown> {
    const out: Record<string, unknown> = {
        campaign_id: AGENT_ONBOARD_CAMPAIGN_ID,
        runtime_mode: getCodriveAgentRuntimeConfig().mode,
    };
    for (const [k, v] of Object.entries(props)) {
        if (v === undefined || v === null || v === '') continue;
        // 防御：任何疑似正文的大字段直接丢弃
        if (typeof v === 'string' && v.length > 200 && /content|text|body|message/i.test(k)) {
            continue;
        }
        out[k] = v;
    }
    return out;
}

/**
 * 上报 Agent 事件。默认 dev console；生产可挂 window.__CODRIVE_AGENT_ANALYTICS__。
 */
export function trackAgentEvent(
    event: AgentTelemetryEventName,
    props: AgentTelemetryProps = {},
): void {
    const payload = sanitize(props);
    try {
        const hook = typeof window !== 'undefined' ? window.__CODRIVE_AGENT_ANALYTICS__ : undefined;
        if (typeof hook === 'function') {
            hook(event, payload);
            return;
        }
    } catch {
        /* ignore hook errors */
    }
    if (import.meta.env.DEV) {
        // eslint-disable-next-line no-console
        console.debug(`[codrive-agent:telemetry] ${event}`, payload);
    }
}

/** 简易计时：stream 打开到结束 */
export function createAgentTimer(): { elapsed: () => number } {
    const t0 = performance.now();
    return {
        elapsed: () => Math.round(performance.now() - t0),
    };
}
