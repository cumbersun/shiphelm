import { trackUsage, usageId } from '@/lib/analytics/usage';
import type { LimenTimelineItem } from './limenMessageAdapter';
import { useAgentOverlayStore } from './store/agentOverlayStore';

let pending: { open_id: string; turn_id: string; thread: string | null; start: number; index: number } | undefined;
export function beginAbeeTurn(open_id: string | null, thread: string | null, index: number) {
    if (!open_id) return {};
    const turn_id = usageId();
    pending = { open_id, turn_id, thread, start: Date.now(), index };
    return { entry: 'fab', open_id, turn_id };
}
export function observeAbeeThread(thread: string | null) {
    if (!pending || !thread) return;
    if (!pending.thread) pending.thread = thread;
    else if (pending.thread !== thread) pending = undefined;
}
export function latestAbeeReplyIndex(timeline: LimenTimelineItem[]) {
    if (!pending) return;
    for (let i = timeline.length - 1; i >= 0; i--) {
        const item = timeline[i];
        if (item.type === 'user') return;
        if (item.type === 'assistant' && item.messageIndex !== undefined) return item.messageIndex;
    }
}
export function observeAbeeReply(thread: string | null, messageIndex: number | undefined) {
    const turn = pending;
    if (!turn || messageIndex === undefined || messageIndex <= turn.index || document.visibilityState === 'hidden') return;
    if (turn.open_id !== useAgentOverlayStore.getState().analyticsOpenId || (turn.thread && turn.thread !== thread)) return;
    pending = undefined;
    const elapsed_ms = Date.now() - turn.start;
    if (elapsed_ms <= 1800_000) trackUsage('abee_reply_visible', { entry: 'fab', open_id: turn.open_id, turn_id: turn.turn_id, elapsed_ms });
}
