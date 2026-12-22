import { useEffect, useState } from 'react';
import type { FeedbackDetail } from '@/api/feedbackApi';

export function formatFeedbackHandlingDuration(ms: number): string {
    const seconds = Math.floor(Math.max(0, ms) / 1000);
    if (seconds < 60) return `已进行 ${seconds} 秒`;
    if (seconds < 3600) return `已进行 ${Math.floor(seconds / 60)} 分钟`;
    if (seconds < 86400) return `已进行 ${Math.floor(seconds / 3600)} 小时`;
    return `已进行 ${Math.floor(seconds / 86400)} 天`;
}

export function FeedbackHandlingDuration({ detail, onRefresh }: { detail: FeedbackDetail; onRefresh: () => void }) {
    const [elapsed, setElapsed] = useState(detail.handlingDurationMs ?? 0);
    useEffect(() => {
        const initial = detail.handlingDurationMs ?? 0;
        setElapsed(initial);
        if (!detail.handlingRunning) return;
        const anchor = performance.now();
        const timer = window.setInterval(() => setElapsed(initial + Math.max(0, performance.now() - anchor)), 1000);
        return () => window.clearInterval(timer);
    }, [detail.handlingDurationMs, detail.handlingMeasuredAt, detail.handlingRunning]);
    useEffect(() => {
        const refresh = () => { if (document.visibilityState === 'visible') onRefresh(); };
        document.addEventListener('visibilitychange', refresh);
        return () => document.removeEventListener('visibilitychange', refresh);
    }, [onRefresh]);
    if (detail.handlingDurationMs === undefined) return null;
    return <span aria-label="工单处理时长" className="whitespace-nowrap text-xs text-[var(--color-text-text-secondary)]">{formatFeedbackHandlingDuration(elapsed)}</span>;
}
