import { useAgentOverlayStore } from './store/agentOverlayStore';
import { useLimenSessionStore } from './store/limenSessionStore';

/**
 * 弃用**悬浮窗入口**（entry='floating'）当前会话，并清掉 Overlay 草稿。
 *
 * F26：这个函数直接写共享的 limenSessionStore，因此**只有悬浮窗自己**可以调它
 * （用户主动点「清空当前对话」）。其它入口要重开会话，用各自 Provider 上的
 * `resetThread()`——跨入口清状态正是 F26 那次事故的成因。
 */
export function clearLimenConversation(): void {
    useLimenSessionStore.getState().setThreadId(null);
    useAgentOverlayStore.getState().setDraft('');
}
