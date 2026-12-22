import type { ReactNode } from 'react';
import { Button as GateButton, Checkbox as GateCheckbox } from '@gate/gate-ui';
import { LocalToolsChevronRightIcon } from './LocalToolsMenuIcons';

/**
 * 「本地工具」V5 面板原子件（Figma 5228:551421 / 5228:545085）。
 *
 * 尺寸与 token 全部取自设计稿：区块间距 24、区块内 8、卡片 px-12/py-8、
 * chip 高 32、Footer 按钮高 28 圆角 99。
 */

/** 面板默认宽度（设计稿 548；Multica 挪出后工具项减少，按需求收窄到 520）。 */
export const LOCAL_TOOLS_PANEL_WIDTH = 520;

/** 二级页列表行高：带描述的选项行 56（Figma 5228:540299），目录行 36（5228:540522）。 */
export const PANEL_ROW_HEIGHT = { option: 56, directory: 36 } as const;

/** 列表最大高度 = 上下内边距 8×2 + 5 条的高度。 */
export function panelListMaxHeight(rowHeight: number): number {
    return 8 * 2 + rowHeight * 5;
}

export function PanelShell({
    children,
    width = LOCAL_TOOLS_PANEL_WIDTH,
}: {
    children: ReactNode;
    width?: number;
}) {
    return (
        <div
            className="flex flex-col items-start rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] drop-shadow-[0px_4px_7px_rgba(0,0,0,0.08)]"
            style={{ width }}
        >
            {children}
        </div>
    );
}

export function PanelBody({ children }: { children: ReactNode }) {
    return (
        <div className="flex w-full shrink-0 flex-col items-start gap-[24px] px-[16px] pt-[20px]">
            {children}
        </div>
    );
}

export function PanelSection({
    label,
    helper,
    children,
}: {
    label: string;
    helper?: string;
    children: ReactNode;
}) {
    return (
        <div className="flex w-full shrink-0 flex-col items-start justify-center gap-[8px] rounded-[6px]">
            <div className="flex w-full shrink-0 items-center justify-between">
                <span className="text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                    {label}
                </span>
                {helper ? (
                    <span className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                        {helper}
                    </span>
                ) : null}
            </div>
            {children}
        </div>
    );
}

/** 工具单选 chip。选中态在设计稿里是描边，不是换底色。 */
export function ToolChip({
    label,
    checked,
    disabled = false,
    shortcut,
    onSelect,
}: {
    label: string;
    checked: boolean;
    disabled?: boolean;
    shortcut?: string;
    onSelect: () => void;
}) {
    return (
        <button
            type="button"
            role="radio"
            aria-checked={checked}
            disabled={disabled}
            className={`flex h-[32px] shrink-0 items-center justify-center gap-[6px] rounded-[6px] border border-solid px-[12px] py-[7.5px] bg-[var(--color-cmpt-input,#f5f6f7)] ${
                checked
                    ? 'border-[var(--color-text-text-primary,#070808)]'
                    : 'border-transparent'
            } ${disabled ? 'cursor-not-allowed opacity-50' : 'cursor-pointer'}`}
            onClick={onSelect}
        >
            <span aria-hidden className="inline-flex size-[16px] shrink-0 items-center justify-center">
                {checked ? (
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                        <path
                            d="M8 11C9.65685 11 11 9.65685 11 8C11 6.34315 9.65685 5 8 5C6.34315 5 5 6.34315 5 8C5 9.65685 6.34315 11 8 11Z"
                            fill="var(--color-cmpt-button-primary,#303236)"
                        />
                        <path
                            d="M16 8C16 12.4183 12.4183 16 8 16C3.58172 16 0 12.4183 0 8C0 3.58172 3.58172 0 8 0C12.4183 0 16 3.58172 16 8ZM14.5 8C14.5 4.41015 11.5899 1.5 8 1.5C4.41015 1.5 1.5 4.41015 1.5 8C1.5 11.5899 4.41015 14.5 8 14.5C11.5899 14.5 14.5 11.5899 14.5 8Z"
                            fill="var(--color-cmpt-button-primary,#303236)"
                        />
                    </svg>
                ) : (
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                        <path
                            d="M1.33333 8C1.33333 4.3181 4.3181 1.33333 8 1.33333C11.6819 1.33333 14.6667 4.3181 14.6667 8C14.6667 11.6819 11.6819 14.6667 8 14.6667C4.3181 14.6667 1.33333 11.6819 1.33333 8ZM8 0C3.58172 0 0 3.58172 0 8C0 12.4183 3.58172 16 8 16C12.4183 16 16 12.4183 16 8C16 3.58172 12.4183 0 8 0Z"
                            fill="var(--color-line-border-strong,#dfe0e2)"
                        />
                    </svg>
                )}
            </span>
            <span className="whitespace-nowrap text-center text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                {label}
            </span>
            {shortcut ? (
                <span className="whitespace-nowrap text-[11px] leading-none text-[var(--color-text-text-tertiary,#a0a3a7)]">
                    {shortcut}
                </span>
            ) : null}
        </button>
    );
}

/** Option 卡片右侧标签：已选为绿色，未选为灰色，卡片禁用时为禁用色。 */
export function OptionTag({
    text,
    tone,
    /** 传入时超出宽度以 … 截断（如 Skill / Agent 名称这类不定长文案） */
    maxWidth,
}: {
    text: string;
    tone: 'success' | 'muted' | 'disabled';
    maxWidth?: number;
}) {
    return (
        <span
            className={`inline-flex shrink-0 items-center justify-center rounded-[2px] px-[4px] ${
                tone === 'success'
                    ? 'bg-[var(--color-cmpt-greenfunct-bg,#eaf9eb)]'
                    : 'bg-[var(--color-cmpt-tag-gray,#f5f6f7)]'
            }`}
        >
            <span
                className={`whitespace-nowrap text-[12px] font-normal leading-[1.3] ${
                    maxWidth ? 'block overflow-hidden text-ellipsis' : ''
                } ${
                    tone === 'success'
                        ? 'text-[var(--color-text-text-success,#2bc235)]'
                        : tone === 'disabled'
                            ? 'text-[var(--color-text-text-disable,#c4c7ca)]'
                            : 'text-[var(--color-text-text-secondary,#84888c)]'
                }`}
                style={maxWidth ? { maxWidth } : undefined}
            >
                {text}
            </span>
        </span>
    );
}

/** 「上下文」「工程」区的条目卡片。 */
export function OptionCard({
    icon,
    title,
    subtitle,
    tag,
    disabled = false,
    fill = false,
    onClick,
}: {
    icon: ReactNode;
    title: string;
    subtitle: string;
    tag?: ReactNode;
    disabled?: boolean;
    /** 与同排卡片等分宽度 */
    fill?: boolean;
    onClick: () => void;
}) {
    return (
        <button
            type="button"
            disabled={disabled}
            className={`flex items-center gap-[8px] rounded-[6px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-[12px] py-[8px] text-left ${
                fill ? 'min-w-px flex-1' : 'w-full'
            } ${
                disabled
                    ? 'cursor-not-allowed'
                    : 'cursor-pointer hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]'
            }`}
            onClick={onClick}
        >
            <span
                aria-hidden
                className={`inline-flex size-[20px] shrink-0 items-center justify-center ${
                    disabled
                        ? 'text-[var(--color-text-text-disable,#c4c7ca)]'
                        : 'text-[var(--color-text-text-primary,#070808)]'
                }`}
            >
                {icon}
            </span>
            <span className="flex min-w-px flex-1 flex-col items-start justify-center gap-[2px]">
                <span
                    className={`w-full truncate text-[14px] font-medium leading-[1.3] ${
                        disabled
                            ? 'text-[var(--color-text-text-disable,#c4c7ca)]'
                            : 'text-[var(--color-text-text-primary,#070808)]'
                    }`}
                >
                    {title}
                </span>
                <span
                    className={`w-full truncate text-[12px] font-normal leading-[1.3] ${
                        disabled
                            ? 'text-[var(--color-text-text-disable,#c4c7ca)]'
                            : 'text-[var(--color-text-text-secondary,#84888c)]'
                    }`}
                >
                    {subtitle}
                </span>
            </span>
            <span className="flex shrink-0 items-center gap-[2px]">
                {tag}
                <LocalToolsChevronRightIcon
                    className={
                        disabled
                            ? 'text-[var(--color-text-text-disable,#c4c7ca)]'
                            : 'text-[var(--color-text-text-secondary,#84888c)]'
                    }
                />
            </span>
        </button>
    );
}

export function PanelFooter({
  confirmLabel,
  confirmDisabled = false,
  busy = false,
  busyLabel = '处理中…',
    leading,
    showCancel = true,
    onCancel,
    onConfirm,
}: {
    confirmLabel: string;
    confirmDisabled?: boolean;
    busy?: boolean;
    busyLabel?: string;
    /** Footer 左侧附加操作 */
    leading?: ReactNode;
    /** 是否显示「取消」（复制 Prompt 面板只有主按钮） */
    showCancel?: boolean;
    onCancel: () => void;
    onConfirm: () => void;
}) {
    return (
        <div className="flex w-full shrink-0 items-center justify-end gap-[12px] rounded-b-[8px] bg-[var(--color-layer-1,#fff)] px-[16px] pb-[16px] pt-[8px]">
            {leading ? <div className="mr-auto flex items-center">{leading}</div> : null}
            {/* gate-ui Button；几何与配色按设计稿 5228:539165 显式钉住（size 档位没有 28px 高） */}
            {showCancel ? (
                <GateButton
                    htmlType="button"
                    type="secondary"
                    size="xs"
                    h={28}
                    px={12}
                    fz={12}
                    radius={99}
                    bg="var(--color-cmpt-button-soft,#f5f6f7)"
                    c="var(--color-text-text-primary,#070808)"
                    className="shrink-0"
                    onClick={onCancel}
                >
                    取消
                </GateButton>
            ) : null}
            <GateButton
                htmlType="button"
                type="primary"
                size="xs"
                h={28}
                px={12}
                fz={12}
                radius={99}
                bg="var(--color-cmpt-button-primary,#303236)"
                c="var(--color-text-inverse-primary,#fff)"
                className="shrink-0"
                loading={busy}
                disabled={confirmDisabled || busy}
                onClick={onConfirm}
            >
                {busy ? busyLabel : confirmLabel}
            </GateButton>
        </div>
    );
}

/** 二级选择页：面板内整页替换，顶部是返回箭头 + 面包屑。 */
export function PanelSubPage({
    title,
    icon,
    children,
    onBack,
    /** 返回按钮的无障碍名称，目录页承担的是「返回上一层」 */
    backLabel = '返回',
}: {
    title: string;
    icon?: ReactNode;
    children: ReactNode;
    onBack: () => void;
    backLabel?: string;
}) {
    return (
        <>
            <div className="flex w-full shrink-0 items-center gap-[12px] border-0 border-b border-solid border-[var(--color-line-divider-divider,#f2f3f4)] p-[16px]">
                <button
                    type="button"
                    aria-label={backLabel}
                    className="inline-flex size-[16px] shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,#84888c)] hover:text-[var(--color-text-text-primary,#070808)]"
                    onClick={onBack}
                >
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden>
                        <path
                            d="M10 4L6 8L10 12"
                            stroke="currentColor"
                            strokeWidth="1.2"
                            strokeLinecap="round"
                            strokeLinejoin="round"
                        />
                    </svg>
                </button>
                <span className="flex min-w-px flex-1 items-center gap-[4px]">
                    {icon ? (
                        <span
                            aria-hidden
                            className="inline-flex size-[16px] shrink-0 items-center justify-center text-[var(--color-text-text-secondary,#84888c)]"
                        >
                            {icon}
                        </span>
                    ) : null}
                    <span className="min-w-px flex-1 truncate text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                        {title}
                    </span>
                </span>
            </div>
            {children}
        </>
    );
}

/**
 * 二级页列表行（Figma 5228:540299 Select_V5/item/medium）：
 * 高 56 = py-10 + 36 内容，控件与文本 gap 12 且垂直居中，描述单行省略。
 */
const PANEL_OPTION_ROW_CLASS =
    'flex w-full cursor-pointer items-center gap-[12px] rounded-[6px] border-0 bg-transparent px-[8px] py-[10px] text-left hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]';

function PanelOptionText({
    title,
    subtitle,
}: {
    title: string;
    subtitle?: string;
}) {
    return (
        <span className="flex min-w-px flex-1 flex-col justify-center gap-[2px]">
            <span className="truncate text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                {title}
            </span>
            {subtitle ? (
                <span
                    className="truncate text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]"
                    title={subtitle}
                >
                    {subtitle}
                </span>
            ) : null}
        </span>
    );
}

/** 二级页里的多选行（Skill 列表）。 */
export function PanelCheckRow({
    title,
    subtitle,
    checked,
    ariaLabel,
    onToggle,
}: {
    title: string;
    subtitle?: string;
    checked: boolean;
    ariaLabel?: string;
    onToggle: () => void;
}) {
    return (
        <button type="button" className={PANEL_OPTION_ROW_CLASS} onClick={onToggle}>
            {/* GateCheckbox 根元素实际宽 24px（16px 方块 + 8px 空 label 占位），
                居中会让方块向左溢出 4px 吃掉行的左 padding，故左对齐。 */}
            <span className="inline-flex size-[16px] shrink-0 items-center justify-start">
                <GateCheckbox
                    checked={checked}
                    size={16}
                    aria-label={ariaLabel ?? title}
                    onClick={(event) => event.stopPropagation()}
                    onChange={onToggle}
                />
            </span>
            <PanelOptionText title={title} subtitle={subtitle} />
        </button>
    );
}

/** 二级页里的单选行。 */
export function PanelRadioRow({
    title,
    subtitle,
    checked,
    onSelect,
}: {
    title: string;
    subtitle?: string;
    checked: boolean;
    onSelect: () => void;
}) {
    return (
        <button
            type="button"
            role="radio"
            aria-checked={checked}
            className={PANEL_OPTION_ROW_CLASS}
            onClick={onSelect}
        >
            <span aria-hidden className="inline-flex size-[16px] shrink-0 items-center justify-center">
                {checked ? (
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                        <path
                            d="M8 11C9.65685 11 11 9.65685 11 8C11 6.34315 9.65685 5 8 5C6.34315 5 5 6.34315 5 8C5 9.65685 6.34315 11 8 11Z"
                            fill="var(--color-cmpt-button-primary,#303236)"
                        />
                        <path
                            d="M16 8C16 12.4183 12.4183 16 8 16C3.58172 16 0 12.4183 0 8C0 3.58172 3.58172 0 8 0C12.4183 0 16 3.58172 16 8ZM14.5 8C14.5 4.41015 11.5899 1.5 8 1.5C4.41015 1.5 1.5 4.41015 1.5 8C1.5 11.5899 4.41015 14.5 8 14.5C11.5899 14.5 14.5 11.5899 14.5 8Z"
                            fill="var(--color-cmpt-button-primary,#303236)"
                        />
                    </svg>
                ) : (
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none">
                        <path
                            d="M1.33333 8C1.33333 4.3181 4.3181 1.33333 8 1.33333C11.6819 1.33333 14.6667 4.3181 14.6667 8C14.6667 11.6819 11.6819 14.6667 8 14.6667C4.3181 14.6667 1.33333 11.6819 1.33333 8ZM8 0C3.58172 0 0 3.58172 0 8C0 12.4183 3.58172 16 8 16C12.4183 16 16 12.4183 16 8C16 3.58172 12.4183 0 8 0Z"
                            fill="var(--color-line-border-strong,#dfe0e2)"
                        />
                    </svg>
                )}
            </span>
            <PanelOptionText title={title} subtitle={subtitle} />
        </button>
    );
}
