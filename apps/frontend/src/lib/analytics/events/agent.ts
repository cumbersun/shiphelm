/** 平台只采集三类 Agent 主指标，其他事件留给现有调试接收方。 */
export const COLLECTED_AGENT_EVENTS = new Set([
    'agent_overlay_open', 'agent_message_sent', 'agent_action_result',
]);
