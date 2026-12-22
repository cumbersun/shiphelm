/**
 * Abee 交互卡（澄清 / 写前确认）的两套外观。
 *
 * 同一份组件被两处消费：Codrive Agent 浮层和动态区。动态区按 V5 设计稿
 * （Figma 6138-282107 澄清态 / 6151-282477 写前确认态）重做了一版，浮层保持原样，
 * 所以样式按 variant 分开，不在组件里硬写。
 */

export type AgentCardVariant = 'overlay' | 'moments';

export interface AgentCardClassNames {
    card: string;
    /**
     * 写前确认卡额外叠的底色。两张稿只有这一处不同：
     * 澄清卡（6138-282288）只有描边没有 fill，写前确认卡（6151-282477）带 --color-bg-secondary。
     */
    cardSurface: string;
    headerGroup: string;
    title: string;
    subtitle: string;
    fieldList: string;
    fieldRow: string;
    fieldLabel: string;
    fieldValue: string;
    questionList: string;
    questionItem: string;
    questionLabel: string;
    textInput: string;
    optionButton: (active: boolean) => string;
    footer: string;
    hint: string;
    actions: string;
    secondaryButton: string;
    primaryButton: string;
}

const OVERLAY: AgentCardClassNames = {
    card: 'flex flex-col gap-3 rounded-xl border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] px-3.5 py-3',
    // 浮层两张卡本来就是同一个底色，不额外区分
    cardSurface: '',
    headerGroup: 'flex flex-col gap-1',
    title: 'text-[13px] font-medium text-[var(--app-text)]',
    subtitle: 'text-[12px] leading-[1.5] text-[var(--app-text-muted)]',
    fieldList: 'flex flex-col gap-1',
    fieldRow: 'flex gap-2 text-[12px]',
    fieldLabel: 'shrink-0 text-[var(--app-text-muted)]',
    fieldValue: 'text-[var(--app-text)]',
    questionList: 'flex flex-col gap-3',
    questionItem: 'flex flex-col gap-1.5',
    questionLabel: 'text-[13px] font-medium text-[var(--app-text)]',
    textInput: 'w-full rounded-md border border-solid border-[var(--app-border)] bg-[var(--app-surface)] px-2.5 py-1.5 text-[13px] text-[var(--app-text)] outline-none focus:border-[var(--app-accent)]',
    optionButton: (active) => [
        'flex items-center gap-1 rounded-md border border-solid px-2.5 py-1 text-[12px] transition-colors disabled:cursor-not-allowed disabled:opacity-50',
        active
            ? 'border-[var(--app-accent)] bg-[color-mix(in_srgb,var(--app-accent)_12%,var(--app-surface))] text-[var(--app-accent)]'
            : 'border-[var(--app-border)] text-[var(--app-text)] hover:bg-[var(--app-surface-alt)]',
    ].join(' '),
    footer: 'flex items-center justify-between gap-2',
    hint: 'text-[11px] text-[var(--app-text-muted)]',
    actions: 'flex items-center gap-2',
    secondaryButton: 'rounded-md border border-solid border-[var(--app-border)] px-3 py-1 text-[12px] text-[var(--app-text-muted)] hover:bg-[var(--app-surface)] disabled:cursor-not-allowed disabled:opacity-50',
    primaryButton: 'rounded-md bg-[var(--agent-composer-send-bg)] px-3 py-1 text-[12px] font-medium text-[var(--agent-composer-send-fg)] hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50',
};

/** 稿子里两个按钮都是 28px 胶囊、12px/500 文字，只有底色和字色不同 */
const MOMENTS_BUTTON_BASE = 'flex h-[28px] shrink-0 items-center justify-center rounded-[99px] border-0 px-3 text-[12px] font-medium leading-[1.3] transition-[opacity,background-color] disabled:cursor-not-allowed disabled:opacity-50';
/* 稿子没标 hover，按 gate 的按钮惯例：soft 换 hover 底色，primary 压一档透明度；enabled: 保证禁用态不响应 */
const MOMENTS_PRIMARY_HOVER = 'enabled:hover:opacity-90';
const MOMENTS_SOFT_HOVER = 'enabled:hover:bg-[var(--color-cmpt-button-soft-hover,#ebecef)]';

const MOMENTS: AgentCardClassNames = {
    card: 'flex flex-col gap-4 rounded-[8px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] p-3',
    cardSurface: 'bg-[var(--color-bg-secondary,#fafafa)]',
    headerGroup: 'flex flex-col gap-1',
    title: 'text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]',
    subtitle: 'text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]',
    fieldList: 'flex flex-col gap-2',
    fieldRow: 'flex w-full items-start gap-4 text-[12px] leading-[1.3]',
    fieldLabel: 'w-12 shrink-0 font-normal text-[var(--color-text-text-secondary,#84888c)]',
    fieldValue: 'min-w-0 flex-1 font-normal text-[var(--color-text-text-primary,#070808)]',
    questionList: 'flex flex-col gap-4',
    questionItem: 'flex flex-col gap-1',
    questionLabel: 'text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,#070808)]',
    textInput: 'w-full rounded-[6px] border-0 bg-[var(--color-cmpt-input,#f5f6f7)] px-2 py-[11px] text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] outline-none placeholder:font-medium placeholder:text-[var(--color-text-text-secondary,#84888c)]',
    optionButton: (active) => [
        MOMENTS_BUTTON_BASE,
        active
            ? `bg-[var(--color-cmpt-button-primary,#303236)] text-[var(--color-text-inverse-primary,#fff)] ${MOMENTS_PRIMARY_HOVER}`
            : `bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] ${MOMENTS_SOFT_HOVER}`,
    ].join(' '),
    footer: 'flex w-full items-center justify-between gap-2',
    hint: 'text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]',
    actions: 'flex items-center gap-2',
    secondaryButton: `${MOMENTS_BUTTON_BASE} bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] ${MOMENTS_SOFT_HOVER}`,
    primaryButton: `${MOMENTS_BUTTON_BASE} bg-[var(--color-cmpt-button-primary,#303236)] text-[var(--color-text-inverse-primary,#fff)] ${MOMENTS_PRIMARY_HOVER}`,
};

export function agentCardClassNames(variant: AgentCardVariant): AgentCardClassNames {
    return variant === 'moments' ? MOMENTS : OVERLAY;
}
