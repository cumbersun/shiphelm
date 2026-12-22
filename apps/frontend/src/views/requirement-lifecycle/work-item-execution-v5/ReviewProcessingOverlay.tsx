import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { useEffect, useState } from 'react';


interface ReviewProcessingOverlayProps {
    message: string;
    subtitle?: string;
    startedAt?: string | null;
}

function formatElapsed(startedAt?: string | null): string | null {
    if (!startedAt) return null;
    const startTime = Date.parse(startedAt);
    if (!Number.isFinite(startTime)) return null;
    const elapsedSeconds = Math.max(0, Math.floor((Date.now() - startTime) / 1000));
    const minutes = Math.floor(elapsedSeconds / 60).toString().padStart(2, '0');
    const seconds = (elapsedSeconds % 60).toString().padStart(2, '0');
    return `${minutes}:${seconds}`;
}

export function ReviewProcessingOverlay({ message, subtitle, startedAt }: ReviewProcessingOverlayProps) {
    const [elapsed, setElapsed] = useState(() => formatElapsed(startedAt));

    useEffect(() => {
        const update = () => setElapsed(formatElapsed(startedAt));
        update();
        if (!startedAt || !Number.isFinite(Date.parse(startedAt))) return undefined;
        const timer = window.setInterval(update, 1000);
        return () => window.clearInterval(timer);
    }, [startedAt]);

    return (
        <div
            className="absolute inset-0 z-10 flex items-center justify-center rounded-[8px] bg-[color-mix(in_srgb,var(--detail-drawer-bg,var(--color-bg-primary))_78%,transparent)] backdrop-blur-[1px]"
            role="status"
            aria-live="polite"
        >
            <div className="flex flex-col items-center gap-3 rounded-[8px] bg-[var(--detail-drawer-bg,var(--color-bg-primary))] px-6 py-5">
                <Loading size={24} />
                <div className="flex flex-col items-center gap-1">
                    <span className="text-[14px] font-medium text-[var(--color-text-text-secondary,#84888c)]">
                        {message}
                    </span>
                    {subtitle ? <span className="text-[12px] text-[var(--color-text-text-tertiary,#a2a6aa)]">{subtitle}</span> : null}
                    {elapsed ? (
                        <span aria-hidden="true" className="text-[12px] tabular-nums text-[var(--color-text-text-tertiary,#a2a6aa)]">
                            已用时 {elapsed}
                        </span>
                    ) : null}
                </div>
            </div>
        </div>
    );
}
