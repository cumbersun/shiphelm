import { useEffect, useState } from 'react';

export const DEFAULT_AGENT_RUN_TIMEOUT_MS = 120_000;
export const MAX_AGENT_RUN_TIMEOUT_MS = 120_000;

/**
 * 允许部署环境缩短等待时间，但不能突破产品约定的 120 秒上限。
 * 未配置、空值、非数字或非正数统一回退到代码默认值。
 */
export function resolveAgentRunTimeoutMs(
    configuredSeconds: string | undefined =
        import.meta.env?.VITE_CODRIVE_AGENT_RUN_TIMEOUT_SECONDS,
): number {
    if (!configuredSeconds?.trim()) return DEFAULT_AGENT_RUN_TIMEOUT_MS;

    const seconds = Number(configuredSeconds);
    if (!Number.isFinite(seconds) || seconds <= 0) {
        return DEFAULT_AGENT_RUN_TIMEOUT_MS;
    }
    return Math.min(
        MAX_AGENT_RUN_TIMEOUT_MS,
        Math.max(1, Math.round(seconds * 1000)),
    );
}

export const AGENT_RUN_TIMEOUT_MS = resolveAgentRunTimeoutMs();
export const AGENT_RUN_TIMEOUT_WARNING_MS = Math.min(
    30_000,
    AGENT_RUN_TIMEOUT_MS,
);

type AgentRunDeadlineState = {
    elapsedMs: number;
    remainingMs: number;
    warning: boolean;
    expired: boolean;
};

function parseTimestamp(value?: string | null): number | null {
    if (!value) return null;
    const timestamp = Date.parse(value);
    return Number.isFinite(timestamp) ? timestamp : null;
}

export function getAgentRunDeadlineState(
    startedAt?: string | null,
    nowMs: number = Date.now(),
): AgentRunDeadlineState | null {
    const startedAtMs = parseTimestamp(startedAt);
    if (startedAtMs === null) return null;

    const elapsedMs = Math.max(0, nowMs - startedAtMs);
    const remainingMs = Math.max(0, AGENT_RUN_TIMEOUT_MS - elapsedMs);
    const expired = elapsedMs >= AGENT_RUN_TIMEOUT_MS;
    return {
        elapsedMs,
        remainingMs,
        warning:
            !expired && remainingMs <= AGENT_RUN_TIMEOUT_WARNING_MS,
        expired,
    };
}

export function formatAgentRunRemainingTime(remainingMs: number): string {
    const safeRemainingMs = Number.isFinite(remainingMs)
        ? Math.max(0, remainingMs)
        : 0;
    const totalSeconds = Math.ceil(safeRemainingMs / 1000);
    if (totalSeconds < 60) return `${totalSeconds} 秒`;

    const minutes = Math.floor(totalSeconds / 60);
    const seconds = String(totalSeconds % 60).padStart(2, '0');
    return `${minutes} 分 ${seconds} 秒`;
}

/** 最后 30 秒显示倒计时；页面从后台恢复时立即按绝对时间校正。 */
export function useAgentRunDeadline(options: {
    startedAt?: string | null;
    running: boolean;
}): AgentRunDeadlineState | null {
    const { startedAt, running } = options;
    const [nowMs, setNowMs] = useState(() => Date.now());

    useEffect(() => {
        if (!running || !startedAt) return undefined;

        const refresh = () => setNowMs(Date.now());
        refresh();
        const timer = window.setInterval(refresh, 1000);
        window.addEventListener('focus', refresh);
        document.addEventListener('visibilitychange', refresh);
        return () => {
            window.clearInterval(timer);
            window.removeEventListener('focus', refresh);
            document.removeEventListener('visibilitychange', refresh);
        };
    }, [running, startedAt]);

    if (!running) return null;
    return getAgentRunDeadlineState(startedAt, nowMs);
}
