/**
 * Context Bar：展示当前页 / thread_bound 上下文摘要（不生成 object_id）
 */
import { IconX } from '@/ui/icons';

type AgentContextBarProps = {
    label: string | null;
    /** default：半屏完整态；compact：悬浮窗 Header 下方紧凑态 */
    density?: 'default' | 'compact';
    boundObjectId?: string | null;
    /** 会话已绑定（thread_bound）提示 */
    boundHint?: string | null;
    /** 开发/Mock 模式角标 */
    mockMode?: boolean;
    bootstrapStatus?: 'idle' | 'loading' | 'ready' | 'error';
    validationOk?: boolean;
    validationReason?: string;
    onRetryBootstrap?: () => void;
    onDismiss?: () => void;
};

export function AgentContextBar({
    label,
    density = 'default',
    boundObjectId,
    boundHint = null,
    mockMode = false,
    bootstrapStatus,
    validationOk = true,
    validationReason,
    onRetryBootstrap,
    onDismiss,
}: AgentContextBarProps) {
    const compact = density === 'compact';
    const bootLoading = bootstrapStatus === 'loading';
    const bootError = bootstrapStatus === 'error';
    const bootReady = bootstrapStatus === 'ready';
    const displayLabel = label || '—';
    const detailSeparator = ' · ';
    const detailSeparatorIndex = displayLabel.indexOf(detailSeparator);
    const contextMeta = detailSeparatorIndex >= 0
        ? displayLabel.slice(0, detailSeparatorIndex + detailSeparator.length)
        : null;
    const contextName = detailSeparatorIndex >= 0
        ? displayLabel.slice(detailSeparatorIndex + detailSeparator.length)
        : null;

    let statusHint: string | null = null;
    if (bootLoading) statusHint = '正在连接会话…';
    else if (bootError) statusHint = '会话初始化失败，请重试';
    else if (!validationOk && validationReason) statusHint = validationReason;
    else if (boundHint) statusHint = boundHint;
    else if (bootReady) statusHint = null;

    return (
        <div
            data-agent-context-bar
            data-density={density}
            data-bootstrap={bootstrapStatus}
            className={[
                'agent-context-glass group relative flex flex-none flex-col',
                compact ? 'min-h-8 justify-center gap-0 py-1 pl-4 pr-10' : 'gap-0.5 py-1.5 pl-4 pr-10',
            ].join(' ')}
        >
            <div className={compact
                ? 'flex min-w-0 items-center gap-2'
                : 'flex min-w-0 items-center gap-2'}>
                <span className={[
                    'flex-none',
                    compact
                        ? 'inline-flex h-6 items-center rounded-[999px] bg-[color-mix(in_srgb,var(--tag03,#666)_16%,transparent)] px-2 py-1 text-[12px] font-medium leading-[1.3] text-[var(--tag03,#666)]'
                        : 'text-[10px] font-semibold uppercase tracking-wide text-[var(--color-text-text-secondary,var(--app-text-muted))]',
                ].join(' ')}>
                    当前上下文
                </span>
                <span
                    className={[
                        'min-w-0 flex-1 truncate text-[var(--color-text-text-secondary,#84888c)]',
                        compact ? 'text-[12px] font-normal leading-[1.3]' : 'text-[12px] font-medium',
                    ].join(' ')}
                    title={label || undefined}
                >
                    {contextMeta && contextName ? (
                        <>
                            <span>{contextMeta}</span>
                            <span className="text-[var(--color-text-text-primary,#070808)]">
                                {contextName}
                            </span>
                        </>
                    ) : displayLabel}
                </span>
                {mockMode && !compact && (
                    <span
                        className="flex-none rounded bg-[var(--app-bg)] px-1.5 py-0.5 text-[10px] font-semibold text-[var(--app-text-muted)]"
                        title="VITE_CODRIVE_AGENT_MOCK=true"
                    >
                        Mock
                    </span>
                )}
                {boundObjectId && (
                    <span
                        className="flex-none rounded bg-[color-mix(in_srgb,var(--app-accent)_12%,transparent)] px-1.5 py-0.5 text-[10px] font-semibold text-[var(--app-accent)]"
                        title="当前会话已关联页面上下文"
                    >
                        已绑定
                    </span>
                )}
            </div>
            {(statusHint || (bootError && onRetryBootstrap)) && (
                <div className={compact
                    ? 'flex items-start gap-1.5'
                    : 'flex items-start gap-2'}>
                    {statusHint && (
                        <p
                            className={[
                                'm-0 min-w-0 flex-1',
                                compact ? 'text-[10px] leading-4' : 'text-[11px]',
                                bootError || !validationOk
                                    ? 'text-[var(--app-danger,#e11d48)]'
                                    : 'text-[var(--app-text-muted)]',
                            ].join(' ')}
                            role={bootError ? 'alert' : undefined}
                        >
                            {statusHint}
                        </p>
                    )}
                    {bootError && onRetryBootstrap && (
                        <button
                            type="button"
                            onClick={onRetryBootstrap}
                            className={[
                                'flex-none font-semibold text-[var(--app-accent)] hover:underline',
                                compact ? 'text-[10px]' : 'text-[11px]',
                            ].join(' ')}
                        >
                            重试
                        </button>
                    )}
                </div>
            )}
            {onDismiss && (
                <button
                    type="button"
                    aria-label="解除页面上下文"
                    title="解除页面上下文"
                    onClick={onDismiss}
                    className="absolute right-1.5 top-1 flex h-6 w-6 items-center justify-center rounded-md text-[var(--app-text-muted)] opacity-70 hover:bg-[var(--app-bg)] hover:text-[var(--app-text)] hover:opacity-100 focus:opacity-100"
                >
                    <IconX size={11} stroke={1.5} aria-hidden />
                </button>
            )}
        </div>
    );
}
