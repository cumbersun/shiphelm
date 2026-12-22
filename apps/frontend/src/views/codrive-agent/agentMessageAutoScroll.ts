type AgentMessageScrollMetrics = {
    scrollHeight: number;
    clientHeight: number;
    scrollTop: number;
};

type AgentMessagePrependMetrics = {
    previousScrollHeight: number;
    previousScrollTop: number;
    nextScrollHeight: number;
};

const AGENT_MESSAGE_BOTTOM_THRESHOLD = 48;

export function isAgentMessageListNearBottom({
    scrollHeight,
    clientHeight,
    scrollTop,
}: AgentMessageScrollMetrics): boolean {
    return scrollHeight - clientHeight - scrollTop <= AGENT_MESSAGE_BOTTOM_THRESHOLD;
}

export function restoreAgentScrollTopAfterPrepend({
    previousScrollHeight,
    previousScrollTop,
    nextScrollHeight,
}: AgentMessagePrependMetrics): number {
    return Math.max(
        0,
        previousScrollTop + (nextScrollHeight - previousScrollHeight),
    );
}
