import type { ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconLink, IconUsers } from '@/ui/icons';

// Keep collaboration chat overlays above the details drawer.
export const COLLAB_CHAT_OVERLAY_Z_INDEX = 1600;

export function CollabChatActions({ children }: { children: ReactNode }) {
    return <div className="flex flex-wrap items-start gap-2 py-1">{children}</div>;
}

type CollabChatActionProps = {
    icon: 'group' | 'link';
    label: string;
    tooltip?: string;
    truncate?: boolean;
} & (
    | { href: string; disabled?: never; onSelect?: never }
    | { href?: never; disabled?: boolean; onSelect: () => void }
);

export function CollabChatAction({ icon, label, tooltip, truncate, href, disabled, onSelect }: CollabChatActionProps) {
    const Icon = icon === 'group' ? IconUsers : IconLink;
    const className = [
        'flex h-[28px] items-center gap-1 rounded-lg border-0 bg-[var(--color-cmpt-button-soft)] px-2 text-left text-[var(--color-text-text-primary)] transition-colors duration-150 motion-reduce:transition-none focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-secondary)]',
        truncate && 'min-w-0 max-w-full',
        disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer hover:bg-[var(--color-cmpt-button-soft-active)] active:bg-[var(--color-cmpt-button-soft-active)]',
    ].filter(Boolean).join(' ');
    const content = (
        <>
            <Icon className="shrink-0" size={14} stroke={1.5} aria-hidden />
            <span className={['text-[12px] font-normal leading-[1.3]', truncate && 'min-w-0 truncate'].filter(Boolean).join(' ')}>
                {label}
            </span>
        </>
    );
    const control = href !== undefined
        ? <a className={`${className} no-underline`} href={href} target="_blank" rel="noopener noreferrer">{content}</a>
        : <button className={className} disabled={disabled} type="button" onClick={onSelect}>{content}</button>;

    return tooltip ? (
        <Tooltip label={tooltip} withinPortal zIndex={COLLAB_CHAT_OVERLAY_Z_INDEX}>
            {control}
        </Tooltip>
    ) : control;
}
