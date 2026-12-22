/**
 * Codrive Agent Overlay 壳层状态（关闭不销毁会话）
 * - drawer：右下角浮窗（点击悬浮球默认）
 * - half：Layout 同级半屏并排（点展开后）
 */
import { create } from 'zustand';
import { trackAgentEvent } from '../telemetry/agentTelemetry';
import type { AgentUserMention } from '@/api/codriveAgentTypes';
import {
    AGENT_HALF_WIDTH_DEFAULT_RATIO,
    clampAgentHalfWidthRatio,
} from '../agentHalfPanelResize';

export type AgentOverlayMode = 'drawer' | 'half';
export type AgentTemporaryLayoutReason = 'requirement_preview';

type AgentTemporaryLayout = {
    reason: AgentTemporaryLayoutReason;
    open: boolean;
    mode: AgentOverlayMode;
};

/** 用户可感知 run 态；与 session / reducer 对齐，由 useAgentStream 同步 */
export type AgentUiState = 'idle' | 'running' | 'waiting_user' | 'completed' | 'failed';

interface AgentOverlayState {
    open: boolean;
    mode: AgentOverlayMode;
    /** 详情面板可见时禁止重新展开半屏，避免遮挡详情内容。 */
    detailOpen: boolean;
    /** 当前打开周期内是否已解除页面上下文。关闭或切页后恢复绑定。 */
    contextDetached: boolean;
    /** 半屏面板宽度占视口比例，仅保留在当前应用会话。 */
    halfWidthRatio: number;
    /** 系统触发的临时布局变化；任一显式用户操作都会取消自动恢复。 */
    temporaryLayout: AgentTemporaryLayout | null;
    /** 壳层进度文案（progress 事件）；后续 SSE 写入 */
    progressText: string | null;
    uiState: AgentUiState;
    /** 草稿：关闭 Overlay 后恢复 */
    draft: string;
    draftMentions: AgentUserMention[];
    analyticsOpenId: string | null;
    openOverlay: (analyticsOpenId?: string) => void;
    closeOverlay: () => void;
    toggleOverlay: () => void;
    setMode: (mode: AgentOverlayMode) => void;
    setHalfWidthRatio: (ratio: number) => void;
    /** 浮窗 ↔ 半屏 */
    toggleHalf: () => void;
    expandToHalf: () => void;
    collapseToDrawer: () => void;
    /** 详情打开时将已展开的半屏 Agent 收起为浮窗。 */
    collapseToDrawerIfHalfOpen: () => void;
    setDetailOpen: (open: boolean) => void;
    beginTemporaryDrawer: (reason: AgentTemporaryLayoutReason) => void;
    restoreTemporaryLayout: (reason: AgentTemporaryLayoutReason) => void;
    setDraft: (draft: string) => void;
    setDraftState: (draft: string, mentions: AgentUserMention[]) => void;
    setUiState: (state: AgentUiState) => void;
    setProgressText: (text: string | null) => void;
    detachContext: () => void;
    restoreContext: () => void;
    /** 认证身份切换时清除所有用户级壳状态。 */
    resetOverlay: () => void;
    /** 半屏 + 路由变化时收起为浮窗（状态保留） */
    collapseOnRouteChange: () => void;
}

const initialAgentOverlayState = {
    analyticsOpenId: null as string | null,
    open: false,
    mode: 'drawer' as AgentOverlayMode,
    detailOpen: false,
    contextDetached: false,
    halfWidthRatio: AGENT_HALF_WIDTH_DEFAULT_RATIO,
    temporaryLayout: null as AgentTemporaryLayout | null,
    progressText: null as string | null,
    uiState: 'idle' as AgentUiState,
    draft: '',
    draftMentions: [] as AgentUserMention[],
};

export const useAgentOverlayStore = create<AgentOverlayState>((set, get) => ({
    ...initialAgentOverlayState,
    openOverlay: (analyticsOpenId) => {
        set({
            analyticsOpenId: analyticsOpenId ?? null,
            open: true,
            mode: 'drawer',
            contextDetached: false,
            temporaryLayout: null,
        });
        trackAgentEvent('agent_overlay_open', { ui_state: get().uiState });
    },
    closeOverlay: () => {
        set({
            analyticsOpenId: null,
            open: false,
            contextDetached: false,
            temporaryLayout: null,
        });
        trackAgentEvent('agent_overlay_close', { ui_state: get().uiState });
    },
    toggleOverlay: () => {
        const { open, uiState } = get();
        if (open) {
            set({
                analyticsOpenId: null,
                open: false,
                contextDetached: false,
                temporaryLayout: null,
            });
            trackAgentEvent('agent_overlay_close', { ui_state: uiState });
        } else {
            set({
                analyticsOpenId: null,
                open: true,
                mode: 'drawer',
                contextDetached: false,
                temporaryLayout: null,
            });
            trackAgentEvent('agent_overlay_open', { ui_state: uiState });
        }
    },
    setMode: (mode) => set({ mode, temporaryLayout: null }),
    setHalfWidthRatio: (halfWidthRatio) =>
        set({
            halfWidthRatio: clampAgentHalfWidthRatio(halfWidthRatio),
        }),
    toggleHalf: () =>
        set({
            mode: get().mode === 'half' ? 'drawer' : 'half',
            temporaryLayout: null,
        }),
    expandToHalf: () =>
        set({ open: true, mode: 'half', temporaryLayout: null }),
    collapseToDrawer: () =>
        set({ open: true, mode: 'drawer', temporaryLayout: null }),
    beginTemporaryDrawer: (reason) => {
        const { open, mode, temporaryLayout } = get();
        if (!open || mode !== 'half' || temporaryLayout) return;
        set({
            open: true,
            mode: 'drawer',
            temporaryLayout: { reason, open, mode },
        });
    },
    restoreTemporaryLayout: (reason) => {
        const temporaryLayout = get().temporaryLayout;
        if (!temporaryLayout || temporaryLayout.reason !== reason) return;
        set({
            open: temporaryLayout.open,
            mode: temporaryLayout.mode,
            temporaryLayout: null,
        });
    },
    setDraft: (draft) => set({ draft, draftMentions: [] }),
    setDetailOpen: (detailOpen) => set({ detailOpen }),
    setDraftState: (draft, draftMentions) => set({ draft, draftMentions }),
    setUiState: (uiState) => set({ uiState }),
    setProgressText: (progressText) => set({ progressText }),
    detachContext: () => set({ contextDetached: true }),
    restoreContext: () => set({ contextDetached: false }),
    resetOverlay: () => set(initialAgentOverlayState),
    /** 半屏并排时切页收起为浮窗；路由层同时恢复页面上下文绑定。 */
    collapseOnRouteChange: () => {
        get().collapseToDrawerIfHalfOpen();
    },
    collapseToDrawerIfHalfOpen: () => {
        const { open, mode } = get();
        if (open && mode === 'half') {
            set({ mode: 'drawer', temporaryLayout: null });
        }
    },
}));
