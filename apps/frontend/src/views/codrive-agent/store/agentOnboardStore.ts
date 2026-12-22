/**
 * Agent 上新引导（L1）独立 store，禁止塞进 useOnboardingStore / Spotlight
 * key: codrive.agent.onboard.dismissed.{campaignId}.{userId}
 */
import { create } from 'zustand';
import { AGENT_ONBOARD_CAMPAIGN_ID } from '../constants/agentCopy';
import { isAgentOnboardFeatureEnabled } from '../featureFlag';
import { trackAgentEvent } from '../telemetry/agentTelemetry';

function storageKey(userId: string, campaignId = AGENT_ONBOARD_CAMPAIGN_ID): string {
    return `codrive.agent.onboard.dismissed.${campaignId}.${userId}`;
}

function readDismissed(userId: string): boolean {
    if (!userId || typeof localStorage === 'undefined') return false;
    try {
        return Boolean(localStorage.getItem(storageKey(userId)));
    } catch {
        return false;
    }
}

function writeDismissed(userId: string): void {
    if (!userId || typeof localStorage === 'undefined') return;
    try {
        localStorage.setItem(storageKey(userId), new Date().toISOString());
    } catch {
        /* private mode / quota */
    }
}

interface AgentOnboardState {
    campaignId: string;
    /** 当前用户是否已 dismiss（需 bindUser 后有效） */
    dismissed: boolean;
    userId: string | null;
    /** 登录后绑定用户并读 localStorage */
    bindUser: (userId: string | null) => void;
    dismiss: () => void;
}

export const useAgentOnboardStore = create<AgentOnboardState>((set, get) => ({
    campaignId: AGENT_ONBOARD_CAMPAIGN_ID,
    dismissed: false,
    userId: null,
    bindUser: (userId) => {
        if (!userId) {
            set({ userId: null, dismissed: false });
            return;
        }
        set({ userId, dismissed: readDismissed(userId) });
    },
    dismiss: () => {
        const { userId, dismissed } = get();
        if (dismissed) return;
        if (userId) writeDismissed(userId);
        set({ dismissed: true });
        trackAgentEvent('agent_onboard_dismiss');
    },
}));

/** 环境开关：默认开启 */
export function isAgentOnboardEnabled(): boolean {
    return isAgentOnboardFeatureEnabled();
}
