import type { AgentUserMention } from '@/api/codriveAgentTypes';
import { createContext, useContext } from 'react';
import { create } from 'zustand';

/**
 * T9-A7：limen 链路的跨实例会话状态。
 * 浮窗/半屏是两个组件实例（fixed 层 vs Layout flex 层），threadId 放组件内
 * state 会在切换形态时丢会话——提升到这里共享；消息历史由 LangGraph SDK
 * useStream 按 threadId 自动恢复，无需自己搬。
 *
 * threadId 本身不做任何持久化（不写 localStorage，也没有后端"单用户单
 * thread"的强制绑定）——每次应用重新启动，浮窗/半屏组件都是从头挂载，
 * resumeAttempted 也重新回到 false，所以每次真正重启应用都会尝试自动接上
 * 最近一次会话（见 LimenAgentOverlay 里的自动恢复 effect），不是"只在第一次
 * 安装时生效一次"。
 */
interface LimenSessionState {
    draft: string;
    draftMentions: AgentUserMention[];
    setDraft: (draft: string) => void;
    setDraftState: (draft: string, mentions: AgentUserMention[]) => void;
    threadId: string | null;
    /**
     * 是否已经决策过"要不要自动恢复最近一次会话"——防止两个组件实例
     * （floating/docked）各自重复触发恢复逻辑，也防止自动恢复的异步请求
     * 在用户已经主动新建/切换会话之后才返回，把 threadId 覆盖回旧值。
     * setThreadId 的任何调用（不论来源）都会顺带把这个标记置为 true。
     */
    resumeAttempted: boolean;
    setThreadId: (threadId: string | null) => void;
    /** 自动恢复逻辑发现"没有可恢复的历史会话"时调用，只标记决策完成，不改 threadId。 */
    markResumeAttempted: () => void;
}

export const createLimenSessionStore = () => create<LimenSessionState>((set) => ({
    draft: '',
    draftMentions: [],
    setDraft: (draft) => set({ draft, draftMentions: [] }),
    setDraftState: (draft, draftMentions) => set({ draft, draftMentions }),
    threadId: null,
    resumeAttempted: false,
    setThreadId: (threadId) => set({ threadId, resumeAttempted: true }),
    markResumeAttempted: () => set({ resumeAttempted: true }),
}));

export const useLimenSessionStore = createLimenSessionStore();
export const LimenScopeContext = createContext({ key: '', spaceId: '', store: useLimenSessionStore });
export function useScopedLimenStore<T>(select: (state: LimenSessionState) => T): T {
    return useContext(LimenScopeContext).store(select);
}
