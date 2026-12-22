import type { Message } from '@langchain/langgraph-sdk';
import { isWriteConfirmationPending } from '@/utils/limenInterrupt';
import type { AnalyticsParams } from './client';

/** 只观察当前主动提交后的工具结果，不把加载历史当作新执行。成败与工具步骤 UI 一致。 */
export function createLimenActionTracker(emit: (props: AnalyticsParams) => void) {
    let active = false;
    let sawLoading = false;
    let activeThreadId: string | null = null;
    const seen = new Set<string>();
    return {
        start(messages: Message[], threadId: string | null = null) {
            activeThreadId = threadId;
            seen.clear();
            for (const message of messages) {
                if (message.type === 'tool' && message.tool_call_id && !isWriteConfirmationPending(message.content)) seen.add(message.tool_call_id);
            }
            active = true;
            sawLoading = false;
        },
        observe(messages: Message[], isLoading: boolean, threadId: string | null = null) {
            if (!active) return;
            // 新建会话首次返回 ID 可以接续；切换已有会话则停止观察，避免补报其历史。
            if (activeThreadId && activeThreadId !== threadId) { active = false; return; }
            activeThreadId = threadId;
            if (isLoading) sawLoading = true;
            const toolNames = new Map<string, string>();
            for (const message of messages) {
                if (message.type !== 'ai') continue;
                for (const tool of message.tool_calls ?? []) {
                    if (tool.id) toolNames.set(tool.id, tool.name);
                }
            }
            for (const message of messages) {
                if (message.type !== 'tool' || !message.tool_call_id || seen.has(message.tool_call_id)) continue;
                if (isWriteConfirmationPending(message.content)) continue;
                seen.add(message.tool_call_id);
                const result = message.status === 'error' ? 'fail' : 'success';
                emit({ input_kind: 'limen', action_id: message.tool_call_id,
                    target: toolNames.get(message.tool_call_id), result, status: result });
            }
            if (sawLoading && !isLoading) active = false;
        },
    };
}
