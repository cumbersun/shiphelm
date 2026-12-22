import { useEffect, useState } from 'react';

function parseTimestamp(value?: string | null): number | null {
    if (!value) return null;

    const timestamp = Date.parse(value);
    return Number.isFinite(timestamp) ? timestamp : null;
}

export function formatAgentElapsedTime(elapsedMs: number): string {
    const safeElapsedMs = Number.isFinite(elapsedMs) ? Math.max(0, elapsedMs) : 0;
    const totalSeconds = Math.floor(safeElapsedMs / 1000);

    if (totalSeconds < 1) return '<1 秒';
    if (totalSeconds < 60) return `${totalSeconds} 秒`;

    const minutes = Math.floor(totalSeconds / 60);
    const seconds = String(totalSeconds % 60).padStart(2, '0');
    return `${minutes} 分 ${seconds} 秒`;
}

export function getAgentElapsedMs(
    startedAt?: string | null,
    completedAt?: string | null,
    nowMs: number = Date.now(),
): number | null {
    const startTimestamp = parseTimestamp(startedAt);
    if (startTimestamp === null) return null;

    const completedTimestamp = parseTimestamp(completedAt);
    return Math.max(0, (completedTimestamp ?? nowMs) - startTimestamp);
}

export function useAgentElapsedTime(options: {
    startedAt?: string | null;
    completedAt?: string | null;
    running: boolean;
}): string | null {
    const { startedAt, completedAt, running } = options;
    const [nowMs, setNowMs] = useState(() => running ? Date.now() : 0);

    useEffect(() => {
        if (!running || !startedAt) return undefined;

        setNowMs(Date.now());
        const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [running, startedAt]);

    if (!running && !completedAt) return null;

    const elapsedMs = getAgentElapsedMs(
        startedAt,
        running ? null : completedAt,
        nowMs,
    );
    return elapsedMs === null ? null : formatAgentElapsedTime(elapsedMs);
}
