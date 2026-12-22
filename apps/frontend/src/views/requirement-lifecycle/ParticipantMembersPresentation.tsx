import { useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Avatar as GateAvatar } from '@gate/gate-ui';

export function ParticipantAvatarStack({
    users,
    maxVisible = 4,
    size = 16,
}: {
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
    maxVisible?: number;
    size?: number;
}) {
    const visibleUsers = users.slice(0, maxVisible);
    const hiddenCount = Math.max(0, users.length - visibleUsers.length);

    return (
        <span className="inline-flex min-w-0 items-center">
            {visibleUsers.map((user, index) => (
                <GateAvatar
                    key={user.userId}
                    size={size}
                    src={user.avatarUrl || null}
                    name={user.label}
                    rounded
                    autoContrast
                    className={`${index > 0 ? '!-ml-1' : ''} shrink-0 !border !border-solid !border-[var(--color-bg-primary,#fff)]`}
                >
                    {!user.avatarUrl && user.label.slice(0, 1)}
                </GateAvatar>
            ))}
            {hiddenCount > 0 ? (
                <span className="-ml-1 inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-full border border-solid border-[var(--color-bg-primary,#fff)] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 text-[10px] font-medium leading-4 text-[var(--color-icon-icon-secondary,#484b51)]">
                    +{hiddenCount}
                </span>
            ) : null}
        </span>
    );
}

export function ParticipantMembersTooltip({
    users,
    children,
    className,
    disabled,
}: {
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
    children: ReactNode;
    className?: string;
    disabled?: boolean;
}) {
    const anchorRef = useRef<HTMLSpanElement>(null);
    const [hoverRect, setHoverRect] = useState<DOMRect | null>(null);
    const open = !disabled && hoverRect && users.length > 0;
    const left = hoverRect ? Math.min(hoverRect.left, Math.max(8, window.innerWidth - 280)) : 0;
    const top = hoverRect ? hoverRect.top - 6 : 0;

    return (
        <>
            <span
                ref={anchorRef}
                className={`flex w-full min-w-0 flex-1 items-center ${className ?? ''}`}
                onMouseEnter={() => setHoverRect(anchorRef.current?.getBoundingClientRect() ?? null)}
                onMouseLeave={() => setHoverRect(null)}
                onFocus={() => setHoverRect(anchorRef.current?.getBoundingClientRect() ?? null)}
                onBlur={() => setHoverRect(null)}
            >
                {children}
            </span>
            {open ? createPortal(
                <div
                    role="tooltip"
                    className="fixed z-[1600] flex max-w-[260px] flex-col gap-1 rounded-md bg-[var(--color-bg-primary,#fff)] px-2 py-2 shadow-[0_8px_24px_rgba(0,0,0,0.12)] ring-1 ring-[var(--color-line-border-subtle,#e5e7eb)]"
                    style={{ left, top, transform: 'translateY(-100%)' }}
                    onMouseEnter={() => setHoverRect(anchorRef.current?.getBoundingClientRect() ?? hoverRect)}
                    onMouseLeave={() => setHoverRect(null)}
                >
                    {users.map((user) => (
                        <div key={user.userId} className="flex min-w-0 items-center gap-1.5">
                            <GateAvatar size={18} src={user.avatarUrl || null} name={user.label} rounded autoContrast className="shrink-0">
                                {!user.avatarUrl && user.label.slice(0, 1)}
                            </GateAvatar>
                            <span className="min-w-0 truncate text-[12px] leading-[1.3] text-[var(--color-text-text-primary,#070808)]">{user.label}</span>
                        </div>
                    ))}
                </div>,
                document.body,
            ) : null}
        </>
    );
}
