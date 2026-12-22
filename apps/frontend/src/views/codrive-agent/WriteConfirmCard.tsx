/**
 * T29 写前确认卡。与 ClarificationCard 的区别是它不收答案，只有"执行 / 取消"两个决定——
 * 后端已经把这次写操作拦下来了（一个字节都没写入），用户点确认才会真正执行。
 *
 * 同构自 ClarificationCard 的外观与禁用口径，只多两件事：
 * 提交后立刻自锁（防重复点击造成第二次执行尝试）、有到期时间就显示倒计时。
 */
import { useEffect, useMemo, useState } from 'react';
import type { WriteConfirmationCardPayload } from '@/utils/limenInterrupt';
import { AgentCardButton } from './AgentCardButton';
import { agentCardClassNames, type AgentCardVariant } from './agentCardStyles';

export type WriteConfirmCardProps = {
    payload: WriteConfirmationCardPayload;
    disabled: boolean;
    onConfirm: () => void;
    onDismiss: () => void;
    /**
     * 外观。`overlay` 是 Codrive Agent 浮层里的原样式；
     * `moments` 按动态区设计稿（Figma 6151-282477）走，两处共用同一份逻辑。
     */
    variant?: AgentCardVariant;
};

/** 把到期时间显示成"还剩 X 分 Y 秒"，过期后卡片自锁并提示重新发起。 */
function useRemainingSeconds(expiresAt?: string): number | null {
    const expiryMs = useMemo(() => {
        if (!expiresAt) return null;
        const parsed = Date.parse(expiresAt);
        return Number.isNaN(parsed) ? null : parsed;
    }, [expiresAt]);
    const [now, setNow] = useState(() => Date.now());

    useEffect(() => {
        if (expiryMs === null) return;
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [expiryMs]);

    if (expiryMs === null) return null;
    return Math.max(0, Math.floor((expiryMs - now) / 1000));
}

function formatRemaining(seconds: number): string {
    const minutes = Math.floor(seconds / 60);
    const rest = seconds % 60;
    return minutes > 0 ? `${minutes} 分 ${rest} 秒` : `${rest} 秒`;
}

export function WriteConfirmCard({ payload, disabled, onConfirm, onDismiss, variant = 'overlay' }: WriteConfirmCardProps) {
    const style = agentCardClassNames(variant);
    const [submitted, setSubmitted] = useState(false);
    const remaining = useRemainingSeconds(payload.expiresAt);
    const expired = remaining !== null && remaining <= 0;
    const locked = disabled || submitted || expired;

    return (
        <div
            data-block="write-confirm-card"
            className={`${style.card} ${style.cardSurface}`.trim()}
        >
            <div className={style.headerGroup}>
                <div className={style.title}>
                    {payload.summary?.action ?? '这个操作会写入数据，需要你确认'}
                </div>
                <div className={style.subtitle}>
                    确认前不会写入任何数据。
                </div>
            </div>

            {payload.summary?.fields?.length ? (
                <div className={style.fieldList}>
                    {payload.summary.fields.map((field) => (
                        <div key={`${field.label}:${field.value}`} className={style.fieldRow}>
                            <span className={style.fieldLabel}>{field.label}</span>
                            <span className={style.fieldValue}>{field.value}</span>
                        </div>
                    ))}
                </div>
            ) : null}

            <div className={style.footer}>
                <span className={style.hint}>
                    {expired
                        ? '确认已超时，请重新发起这次操作。'
                        : remaining !== null
                            ? `${formatRemaining(remaining)}后失效`
                            : ''}
                </span>
                <div className={style.actions}>
                    <AgentCardButton disabled={disabled || submitted} style={style} tone="secondary" variant={variant} onClick={onDismiss}>
                        取消
                    </AgentCardButton>
                    <AgentCardButton
                        disabled={locked}
                        style={style}
                        tone="primary"
                        variant={variant}
                        onClick={() => {
                            // 先自锁再回调：这一步之后的任何一次点击都不该再产生第二次执行尝试。
                            setSubmitted(true);
                            onConfirm();
                        }}
                    >
                        确认执行
                    </AgentCardButton>
                </div>
            </div>
        </div>
    );
}
