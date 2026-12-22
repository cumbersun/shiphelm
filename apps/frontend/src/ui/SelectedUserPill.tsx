import { Avatar } from '@gate/gate-ui';
import { IconX } from './icons';
import type { UserPickerOption } from './userSelectOptions';

export function SelectedUserPill({ person, disabled, onRemove, withAvatar = true, maxWidth }: {
    person: UserPickerOption;
    disabled?: boolean;
    withAvatar?: boolean;
    maxWidth?: number;
    onRemove: () => void;
}) {
    return <span title={maxWidth ? person.label : undefined} style={maxWidth ? { maxWidth: `min(${maxWidth}px, 100%)` } : undefined} className="inline-flex min-h-[28px] max-w-full items-center gap-2 rounded-full border border-solid border-[var(--color-line-border-subtle)] bg-[var(--color-bg-primary)] py-0 pl-1 pr-2 text-[13px] font-normal leading-5 text-[var(--color-text-text-primary)]">
        <span className="inline-flex min-w-0 items-center gap-1">
            {withAvatar && !person.value.startsWith('group:') ? <Avatar size={20} name={person.label} src={person.avatarUrl} rounded bg="var(--color-cmpt-component-hover)" className="shrink-0">{person.avatarUrl ? undefined : person.label.slice(0, 1)}</Avatar> : null}
            <span className="min-w-0 truncate">{person.label}</span>
        </span>
        <button type="button" disabled={disabled} aria-label={`移除 ${person.label}`}
            className="inline-flex size-3 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-tertiary)] hover:text-[var(--color-text-text-primary)] disabled:cursor-not-allowed"
            onMouseDown={event => { event.preventDefault(); event.stopPropagation(); }}
            onClick={event => { event.preventDefault(); event.stopPropagation(); onRemove(); }}>
            <IconX size={12} aria-hidden="true" />
        </button>
    </span>;
}
