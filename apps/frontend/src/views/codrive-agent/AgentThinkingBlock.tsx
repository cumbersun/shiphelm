/**
 * 折叠式处理过程：摘要 + 展开后的用户可理解步骤
 * 数据来自协议 progress 事件投影，不进历史正文。
 */
import { useEffect, useRef, useState } from 'react';
import type { ThinkingBlock, ThinkingStep } from './sse/agentStreamReducer';
import { useAgentElapsedTime } from './agentElapsedTime';
import {
    formatAgentRunRemainingTime,
    useAgentRunDeadline,
} from './agentRunTimeout';
import {
    resolveCompletedStepText,
    resolveThinkingPresentation,
    stripThinkingStepTerminalPeriod,
    stripThinkingSummaryTerminalPunctuation,
} from './agentThinkingPresentation';

type AgentThinkingBlockProps = {
    thinking?: ThinkingBlock | null;
    /** 尚未收到首个 progress 时，沿用用户消息发送时间 */
    startedAt?: string;
    /** 已发送请求、尚未收到首个 progress 时的即时反馈 */
    pending?: boolean;
    /** 默认折叠；running 时也可手动展开看工具 */
    defaultExpanded?: boolean;
    /** Limen 对话使用 Codrive V5 的紧凑状态行，默认样式保持兼容。 */
    variant?: 'default' | 'limenV5';
};

const THINKING_LABEL = '处理中';

function LimenProcessingIcon() {
    return (
        <svg
            data-thinking-processing-icon="true"
            aria-hidden="true"
            className="mr-0.5 block size-4 flex-none"
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
        >
            <path
                d="M13.467 7.99992C13.4668 4.98088 11.0192 2.53377 8.00016 2.53377C4.98121 2.53391 2.53416 4.98097 2.53402 7.99992C2.53402 11.019 4.98113 13.4666 8.00016 13.4667C11.0193 13.4667 13.467 11.0191 13.467 7.99992ZM14.6668 7.99992C14.6668 11.6818 11.6821 14.6666 8.00016 14.6666C4.31838 14.6664 1.3335 11.6817 1.3335 7.99992C1.33364 4.31823 4.31847 1.33339 8.00016 1.33325C11.682 1.33325 14.6667 4.31814 14.6668 7.99992Z"
                fill="#2BC235"
            />
            <path
                d="M8.60042 5.16658V8.29158L10.672 9.33651L10.1317 10.4081L7.72998 9.19718C7.52772 9.09519 7.3999 8.8879 7.3999 8.66138V5.16658H8.60042Z"
                fill="#2BC235"
            />
        </svg>
    );
}

function toolStatusLabel(status?: string) {
    switch (status) {
        case 'succeeded':
            return '完成';
        case 'failed':
            return '失败';
        case 'awaiting_confirmation':
            return '待确认';
        case 'cancelled':
            return '已终止';
        case 'running':
            return '进行中';
        default:
            return status || '';
    }
}

function StepRow({
    step,
    current,
    completed,
    variant,
}: {
    step: ThinkingStep;
    current: boolean;
    completed: boolean;
    variant: 'default' | 'limenV5';
}) {
    const isTool = step.kind === 'tool';
    const failed = isTool && step.toolStatus === 'failed';
    const isLimenV5 = variant === 'limenV5';
    return (
        <li
            data-thinking-step={step.id}
            data-step-kind={step.kind}
            data-current={current || undefined}
            className={[
                isLimenV5
                    ? 'list-item py-0 pl-0 text-[10px] leading-[150%] text-[var(--color-text-text-secondary,#84888c)] marker:text-[var(--color-text-text-secondary,#84888c)]'
                    : 'relative flex gap-1.5 py-[3px] pl-3',
            ].join(' ')}
        >
            {!isLimenV5 && (
                <span
                    aria-hidden
                    className={[
                        'absolute left-0 top-[9px] h-[5px] w-[5px] rounded-full',
                        current
                        ? 'agent-thinking-current-dot bg-[var(--app-accent)]'
                        : failed
                          ? 'bg-[var(--app-danger,#e11d48)]'
                          : 'bg-[color-mix(in_srgb,var(--app-text-muted)_60%,transparent)]',
                    ].join(' ')}
                />
            )}
            <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-baseline gap-x-1 gap-y-0">
                    {/* T62.1：非 tool（叙述性）步骤字号比正文小一号——10px vs 工具步骤的 11px。 */}
                    <span className={[
                        isLimenV5 ? 'text-[10px]' : isTool ? 'text-[11px]' : 'text-[10px]',
                        isLimenV5 ? 'leading-[150%]' : 'leading-[17px]',
                        isLimenV5
                            ? 'text-[var(--color-text-text-secondary,#84888c)]'
                            : current
                              ? 'text-[var(--app-text)]'
                              : 'text-[var(--app-text-secondary)]',
                    ].join(' ')}>
                        {stripThinkingStepTerminalPeriod(
                            completed ? resolveCompletedStepText(step) : step.text,
                        )}
                    </span>
                    {isTool && step.toolStatus && step.toolStatus !== 'succeeded' && (
                        <span className={failed
                            ? 'text-[10px] font-medium text-[var(--app-danger,#e11d48)]'
                            : 'text-[10px] font-medium text-[var(--app-accent)]'}>
                            {toolStatusLabel(step.toolStatus)}
                        </span>
                    )}
                </div>
                {step.detail && (
                    <p className={isLimenV5
                        ? 'm-0 text-[10px] leading-[150%] text-[var(--color-text-text-secondary,#84888c)]'
                        : 'm-0 text-[10px] leading-[15px] text-[var(--app-text-muted)]'}>
                        {stripThinkingStepTerminalPeriod(step.detail)}
                    </p>
                )}
            </div>
        </li>
    );
}

function LimenCompletedIcon() {
    return (
        <svg
            data-thinking-completed-icon
            aria-hidden="true"
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            className="size-4 flex-none text-[var(--color-text-text-secondary,#84888c)]"
        >
            <path d="M11.8368 6.3951L7.82959 10.4016C7.59529 10.6359 7.21495 10.6359 6.98063 10.4016L4.53337 7.95435L5.38232 7.10539L7.40511 9.12817L10.9878 5.54614L11.8368 6.3951Z" fill="currentColor" />
            <path d="M8.00016 1.33325C11.6821 1.33325 14.6668 4.31802 14.6668 7.99992C14.6668 11.6818 11.6821 14.6666 8.00016 14.6666C4.31826 14.6666 1.3335 11.6818 1.3335 7.99992C1.3335 4.31802 4.31826 1.33325 8.00016 1.33325ZM8.00016 2.53312C4.98101 2.53312 2.53337 4.98076 2.53337 7.99992C2.53337 11.0191 4.98101 13.4667 8.00016 13.4667C11.0193 13.4667 13.467 11.0191 13.467 7.99992C13.467 4.98076 11.0193 2.53312 8.00016 2.53312Z" fill="currentColor" />
        </svg>
    );
}

function LimenStatusDivider() {
    return (
        <span
            data-thinking-divider
            aria-hidden="true"
            className="mx-1.5 h-2.5 w-px flex-none bg-[var(--color-line-divider-short-divider,#c4c7ca)]"
        />
    );
}

function LimenDisclosureIcon({ expanded }: { expanded: boolean }) {
    return (
        <svg
            data-thinking-disclosure
            aria-hidden="true"
            width="12"
            height="12"
            viewBox="0 0 12 12"
            fill="none"
            className="block size-3 flex-none"
        >
            <path
                d={expanded
                    ? 'M6.18346 4.31079C6.09074 4.19035 5.9091 4.19035 5.81638 4.31079L3.47869 7.34755C3.36144 7.49986 3.47002 7.72046 3.66222 7.72046H8.33762C8.52982 7.72046 8.6384 7.49986 8.52115 7.34755L6.18346 4.31079Z'
                    : 'M5.81638 7.93921C5.9091 8.05965 6.09074 8.05965 6.18346 7.93921L8.52115 4.90245C8.6384 4.75014 8.52982 4.52954 8.33762 4.52954H3.66222C3.47002 4.52954 3.36144 4.75014 3.47869 4.90245L5.81638 7.93921Z'}
                fill="#A0A3A7"
            />
        </svg>
    );
}

export function AgentThinkingBlock({
    thinking,
    startedAt,
    pending = false,
    defaultExpanded = false,
    variant = 'default',
}: AgentThinkingBlockProps) {
    const presentation = thinking
        ? resolveThinkingPresentation(thinking)
        : {
              running: pending,
              summary: '正在理解你的请求…',
              metrics: null,
              currentStepId: null,
          };
    const [expanded, setExpanded] = useState(defaultExpanded);
    const manualOverrideRef = useRef(false);
    const runId = thinking?.runId ?? null;
    const collapsedSummary = stripThinkingSummaryTerminalPunctuation(
        presentation.summary,
    );
    const elapsedTime = useAgentElapsedTime({
        startedAt: thinking?.startedAt ?? startedAt,
        completedAt: thinking?.completedAt,
        running: presentation.running,
    });
    const deadline = useAgentRunDeadline({
        startedAt: thinking?.startedAt ?? startedAt,
        running: presentation.running,
    });
    const isLimenV5 = variant === 'limenV5';
    const v5SecondaryTextClass = 'text-[var(--color-text-text-secondary,#84888c)]';
    const v5TertiaryTextClass = 'text-[var(--color-text-text-tertiary,#a0a3a7)]';
    const v5Metrics = presentation.metrics?.replace(/\s+/g, '') ?? null;
    const v5Elapsed = elapsedTime ? `耗时${elapsedTime.replace(/\s+/g, '')}` : null;

    // 每轮按调用方默认值初始化；若用户本轮手动控制过，则完成时尊重其选择。
    useEffect(() => {
        manualOverrideRef.current = false;
        setExpanded(defaultExpanded);
    }, [defaultExpanded, runId]);

    useEffect(() => {
        if (presentation.running || manualOverrideRef.current) return;
        const timer = window.setTimeout(() => setExpanded(false), 400);
        return () => window.clearTimeout(timer);
    }, [presentation.running, runId]);

    if (!pending && !thinking?.steps.length) return null;

    return (
        <section
            data-agent-thinking
            data-run-id={runId || undefined}
            data-status={thinking?.status ?? 'pending'}
            className={isLimenV5
                ? 'w-full max-w-full overflow-hidden bg-transparent'
                : 'mx-2 w-full max-w-[92%] overflow-hidden rounded-[10px] bg-transparent'}
        >
            <button
                type="button"
                disabled={!thinking?.steps.length}
                onClick={() => {
                    if (!thinking?.steps.length) return;
                    manualOverrideRef.current = true;
                    setExpanded((value) => !value);
                }}
                aria-expanded={thinking?.steps.length ? expanded : undefined}
                title={[
                    collapsedSummary,
                    presentation.metrics,
                    elapsedTime ? `耗时 ${elapsedTime}` : null,
                ].filter(Boolean).join(' · ')}
                className={[
                    isLimenV5
                        ? 'flex h-4 w-fit max-w-full items-center gap-0 border-0 bg-transparent p-0 text-left font-tag text-[12px] font-normal leading-[1.3] disabled:cursor-default'
                        : 'flex min-h-8 w-full items-center gap-2 border-0 bg-transparent px-3 py-1.5 text-left disabled:cursor-default',
                ].join(' ')}
            >
                {isLimenV5 ? (
                    presentation.running ? (
                        <>
                            <LimenProcessingIcon />
                            <span
                                className="agent-processing-shimmer-label flex-none"
                                aria-label={THINKING_LABEL}
                            >
                                {THINKING_LABEL}
                            </span>
                            <LimenStatusDivider />
                            <span className={`min-w-0 truncate ${v5TertiaryTextClass}`}>
                                {collapsedSummary}
                            </span>
                        </>
                    ) : (
                        <>
                            {presentation.outcome === 'completed' ? (
                                <LimenCompletedIcon />
                            ) : (
                                <span
                                    aria-hidden
                                    className={`inline-block h-1.5 w-1.5 flex-none rounded-full bg-current ${v5SecondaryTextClass}`}
                                />
                            )}
                            <span className={`ml-0.5 min-w-0 truncate ${v5SecondaryTextClass}`}>
                                {collapsedSummary}
                            </span>
                        </>
                    )
                ) : presentation.running ? (
                    <span className="flex min-w-0 items-baseline text-[12px] font-medium text-[var(--app-text-secondary)]">
                        <span
                            className="agent-thinking-shimmer-label flex flex-none"
                            aria-label={THINKING_LABEL}
                        >
                            {THINKING_LABEL}
                        </span>
                        <span aria-hidden className="flex-none">：</span>
                        <span className="min-w-0 truncate">
                            {collapsedSummary}
                        </span>
                    </span>
                ) : (
                    <>
                        <span
                            aria-hidden
                            className="inline-block h-1.5 w-1.5 flex-none rounded-full bg-[var(--app-text-muted)]"
                        />
                        <span className="min-w-0 truncate text-[12px] font-medium text-[var(--app-text-secondary)]">
                            {collapsedSummary}
                        </span>
                    </>
                )}
                {isLimenV5 ? (
                    <>
                        {(presentation.running ? v5Metrics : v5Elapsed) && (
                            <>
                                <LimenStatusDivider />
                                <span className={`flex-none tabular-nums ${v5TertiaryTextClass}`}>
                                    {presentation.running ? v5Metrics : v5Elapsed}
                                </span>
                            </>
                        )}
                        {(presentation.running ? v5Elapsed : v5Metrics) && (
                            <>
                                <LimenStatusDivider />
                                <span className={`flex-none tabular-nums ${v5TertiaryTextClass}`}>
                                    {presentation.running ? v5Elapsed : v5Metrics}
                                </span>
                            </>
                        )}
                    </>
                ) : presentation.metrics && (
                    <>
                        <span
                            aria-hidden="true"
                            className="flex-none text-[10px] text-[var(--app-text-muted)]"
                        >
                            ·
                        </span>
                        <span className="flex-none text-[10px] text-[var(--app-text-muted)]">
                            {presentation.metrics}
                        </span>
                    </>
                )}
                {!isLimenV5 && elapsedTime && (
                    <>
                        <span
                            aria-hidden="true"
                            className="flex-none text-[10px] text-[var(--app-text-muted)]"
                        >
                            ·
                        </span>
                        <span
                            data-thinking-elapsed
                            className="flex-none text-[10px] tabular-nums text-[var(--app-text-muted)]"
                        >
                            {`耗时 ${elapsedTime}`}
                        </span>
                    </>
                )}
                {deadline?.warning && (
                    <>
                        {isLimenV5 ? (
                            <LimenStatusDivider />
                        ) : (
                            <span
                                aria-hidden="true"
                                className="flex-none text-[10px] text-[var(--app-warning,#d97706)]"
                            >
                                ·
                            </span>
                        )}
                        <span
                            data-thinking-timeout-warning
                            className={isLimenV5
                                ? 'flex-none tabular-nums text-[var(--app-warning,#d97706)]'
                                : 'flex-none text-[10px] tabular-nums text-[var(--app-warning,#d97706)]'}
                        >
                            {isLimenV5
                                ? `剩余${formatAgentRunRemainingTime(deadline.remainingMs).replace(/\s+/g, '')}`
                                : `剩余 ${formatAgentRunRemainingTime(deadline.remainingMs)}`}
                        </span>
                    </>
                )}
                {Boolean(thinking?.steps.length) && (
                    isLimenV5 ? (
                        <span className="ml-0.5 inline-flex h-4 w-3 flex-none items-center justify-center self-center leading-none">
                            <LimenDisclosureIcon expanded={expanded} />
                        </span>
                    ) : (
                        <span
                            data-thinking-disclosure
                            aria-hidden
                            className={[
                                'flex-none text-[10px] text-[var(--app-text-muted)] transition-transform',
                                expanded ? 'rotate-180' : '',
                            ].join(' ')}
                        >
                            ▾
                        </span>
                    )
                )}
            </button>

            {expanded && Boolean(thinking?.steps.length) && (
                <div className={isLimenV5 ? 'px-3 pb-0 pt-2' : 'px-3 pb-2.5'}>
                    <ol className={isLimenV5
                        ? 'm-0 list-disc space-y-0 pl-4'
                        : 'm-0 list-none p-0'}>
                        {thinking?.steps.map((step) => (
                            <StepRow
                                key={step.id}
                                step={step}
                                current={step.id === presentation.currentStepId}
                                completed={presentation.outcome === 'completed'}
                                variant={variant}
                            />
                        ))}
                    </ol>
                </div>
            )}
        </section>
    );
}
