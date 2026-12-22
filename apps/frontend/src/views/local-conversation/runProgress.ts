import type { RunEvent } from './session';

// View-only progress: never changes Run status or sends another request.
export function runProgress(events: RunEvent[]): { label: string; retrying: boolean } {
    const activeTools = new Set<string>();
    const approvals = new Set<string>();
    const interactions = new Map<string, string>();
    const reviews = new Set<string>();
    let retrying = false;
    let label = '等待模型回复';
    for (const event of events) {
        const data = event.data;
        const id = typeof data.call_id === 'string' ? data.call_id : '';
        if (event.name === 'provider.connection.retrying') retrying = true;
        else if (event.name === 'provider.connection.recovered') retrying = false;
        else if (event.name === 'tool_use.started') {
            if (id) activeTools.add(id);
            retrying = false;
            label = '正在执行工具';
        } else if (event.name === 'tool_result.completed') {
            activeTools.delete(id);
            retrying = false;
            label = '等待模型回复';
        } else if (event.name === 'text.delta' || event.name === 'thinking.delta') {
            retrying = false;
            label = event.name === 'text.delta' ? '正在生成回复' : '正在思考';
        } else if (event.name === 'approval.requested') approvals.add(String(data.approval_id));
        else if (event.name === 'approval.resolved') approvals.delete(String(data.approval_id));
        else if (event.name === 'interaction.requested') {
            const details = data.details as Record<string, unknown> | undefined;
            if (data.kind !== 'codex/request_user_input' || details?.isBlocking !== false) interactions.set(String(data.interaction_id), String(data.kind));
        }
        else if (event.name === 'interaction.resolved') interactions.delete(String(data.interaction_id));
        else if (event.name === 'approval.auto_review.started') reviews.add(String(data.reviewId));
        else if (event.name === 'approval.auto_review.completed') reviews.delete(String(data.reviewId));
    }
    if (interactions.size) return { label: [...interactions.values()].some(kind => kind === 'cursor/ask_question' || kind === 'codex/request_user_input') ? '等待你回答' : '等待你确认计划', retrying: false };
    if (approvals.size) return { label: '等待你批准', retrying: false };
    if (reviews.size) return { label: '正在审查操作', retrying: false };
    if (retrying) return { label: '连接异常，正在重试', retrying: true };
    if (activeTools.size) return { label: '正在执行工具', retrying: false };
    return { label, retrying: false };
}
