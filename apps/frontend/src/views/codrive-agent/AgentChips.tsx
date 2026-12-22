import type { LocalAgentChip } from './constants/agentCopy';

type AgentChipsProps = {
    chips?: LocalAgentChip[];
    disabled?: boolean;
    onSelect: (chip: LocalAgentChip) => void;
};

function chipClass(kind?: LocalAgentChip['kind'], disabled?: boolean) {
    const base =
        'inline-flex h-[28px] min-h-[28px] items-center gap-1 rounded-[99px] bg-[var(--color-cmpt-button-soft,var(--app-surface-alt))] px-3 font-tag text-[12px] font-medium leading-[1.3] transition-[background-color,color,transform] enabled:active:scale-[0.96] disabled:cursor-not-allowed disabled:bg-[var(--color-cmpt-button-soft,#f5f6f7)] disabled:text-[var(--color-text-text-disabled,#c4c7ca)]';
    if (disabled) {
        return `${base} text-[var(--color-text-text-disabled,#c4c7ca)]`;
    }
    switch (kind) {
        case 'primary':
            return `${base} text-[var(--color-link-default,#0068ff)] hover:bg-[color-mix(in_srgb,var(--color-link-default,#0068ff)_8%,var(--app-surface-alt))]`;
        case 'danger':
            return `${base} text-[var(--app-danger,#e11d48)] hover:bg-[color-mix(in_srgb,var(--app-danger,#e11d48)_7%,var(--app-surface-alt))]`;
        case 'question':
            return `${base} text-[var(--app-text)] hover:bg-[color-mix(in_srgb,var(--app-text)_8%,var(--app-surface-alt))] hover:text-[var(--color-link-default,#0068ff)]`;
        default:
            return `${base} text-[var(--app-text)] hover:bg-[color-mix(in_srgb,var(--app-text)_8%,var(--app-surface-alt))] hover:text-[var(--color-link-default,#0068ff)]`;
    }
}

/**
 * 会话建议 Chips：本地 / 服务端 / 确认 / 追问候选；点击转 text 发送
 */
export function AgentChips({
    chips = [],
    disabled = false,
    onSelect,
}: AgentChipsProps) {
    if (!chips.length) return null;

    return (
        <div
            role="list"
            aria-label="快捷建议"
            className="flex flex-wrap gap-2"
        >
            {chips.map((chip) => (
                <button
                    key={chip.key}
                    type="button"
                    role="listitem"
                    disabled={disabled}
                    onClick={() => onSelect(chip)}
                    className={chipClass(chip.kind, disabled)}
                >
                    {chip.label}
                </button>
            ))}
        </div>
    );
}
