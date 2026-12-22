import { Avatar } from '@gate/gate-ui';
import * as GatePopoverModule from '@gate/popover';
import { useRef, useState, type KeyboardEvent } from 'react';

type PopoverComponent = typeof GatePopoverModule.Popover;
const gatePopoverCompat = GatePopoverModule as unknown as {
    Popover?: PopoverComponent;
    default?: { Popover?: PopoverComponent };
};
const Popover = gatePopoverCompat.Popover ?? gatePopoverCompat.default!.Popover!;

export interface AvatarStackItem {
    id: string;
    name: string;
    avatarUrl?: string | null;
    description?: string;
}

export interface AvatarStackProps {
    items: AvatarStackItem[];
    maxVisible?: number;
    size?: number;
    expandedSize?: number;
    emptyText?: string;
    ariaLabel?: string;
    triggerNameMaxWidth?: number;
    overlap?: boolean;
    className?: string;
    expandOnMultiple?: boolean;
    showNames?: boolean;
    triggerName?: string;
}

function getInitial(name: string) {
    return name.trim().slice(0, 1).toUpperCase() || '?';
}

export function AvatarStack({
    items,
    maxVisible = 1,
    size = 28,
    expandedSize = 20,
    emptyText = '未配置',
    ariaLabel = '查看成员列表',
    className,
    triggerNameMaxWidth = 220,
    overlap = false,
    expandOnMultiple = false,
    showNames = true,
    triggerName,
}: AvatarStackProps) {
    const [open, setOpen] = useState(false);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const dismissOnEscape = (event: KeyboardEvent) => {
        if (event.key !== 'Escape' || !open) return;
        event.preventDefault();
        event.stopPropagation();
        setOpen(false);
        triggerRef.current?.focus();
    };
    const visibleItems = items.slice(0, maxVisible);
    const restCount = Math.max(items.length - visibleItems.length, 0);
    const canExpand = expandOnMultiple ? items.length > 1 : items.length > maxVisible;
    const namesText = triggerName ?? items.map((item) => item.name).join('、');
    const titleText = items.map((item) => item.name).join('、');
    const triggerNameStyle = triggerNameMaxWidth && triggerNameMaxWidth > 0
        ? { maxWidth: triggerNameMaxWidth }
        : undefined;

    if (items.length === 0) {
        return <span className="font-normal leading-[1.5] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{emptyText}</span>;
    }

    const overflowCount = restCount > 0 ? (
        <span className="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-[var(--tag-p3,rgba(102,102,102,0.1))] px-2 text-[14px] font-normal leading-[1.3] text-[var(--tag-p3,#666)]">
            +{restCount}
        </span>
    ) : null;

    const content = overlap ? (
        <>
            <span data-avatar-stack-overlap className="inline-flex shrink-0 items-center">
                {visibleItems.map((item, index) => (
                    <span
                        key={item.id}
                        className="relative inline-flex shrink-0 rounded-full ring-1 ring-[var(--color-bg-primary,var(--app-surface))]"
                        style={{ marginInlineStart: index === 0 ? 0 : -6, zIndex: visibleItems.length - index }}
                    >
                        <Avatar
                            src={item.avatarUrl || null}
                            name={item.name}
                            alt={item.name}
                            size={size}
                            rounded
                            autoContrast
                        >
                            {!item.avatarUrl ? getInitial(item.name) : null}
                        </Avatar>
                    </span>
                ))}
            </span>
            {overflowCount}
            {showNames ? (
                <span
                    className="min-w-0 truncate font-normal leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]"
                    style={triggerNameStyle}
                    title={titleText}
                >
                    {namesText}
                </span>
            ) : null}
        </>
    ) : (
        <>
            {visibleItems.map((item) => (
                <span key={item.id} className="inline-flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
                    <Avatar
                        src={item.avatarUrl || null}
                        name={item.name}
                        alt={item.name}
                        size={size}
                        rounded
                        autoContrast
                        className="shrink-0"
                    >
                        {!item.avatarUrl ? getInitial(item.name) : null}
                    </Avatar>
                    {showNames ? (
                        <span
                            className="min-w-0 truncate font-normal leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]"
                            style={triggerNameStyle}
                            title={item.name}
                        >
                            {item.name}
                        </span>
                    ) : null}
                </span>
            ))}
            {overflowCount}
        </>
    );

    if (!canExpand) {
        return (
            <div className={`inline-flex min-w-0 max-w-full items-center gap-1 overflow-hidden${className ? ` ${className}` : ''}`}>
                {content}
            </div>
        );
    }

    const popoverContent = (
        <div
            onKeyDownCapture={dismissOnEscape}
            role="list"
            aria-label={ariaLabel}
            className="flex flex-col rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-layer-1,var(--app-surface))] px-3 py-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)]"
            onClick={(event) => event.stopPropagation()}
        >
            <div className="max-h-[240px] overflow-y-auto">
                {items.map((item) => (
                    <div key={item.id} role="listitem" className="flex h-10 items-center px-2 py-1.5">
                        <div
                            className="inline-flex items-center gap-1 rounded-full border border-solid border-[color:var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] py-1 pl-1 pr-2"
                            data-avatar-stack-popup-item
                        >
                            <Avatar
                                src={item.avatarUrl || null}
                                name={item.name}
                                alt={item.name}
                                size={expandedSize}
                                rounded
                                autoContrast
                                className="shrink-0"
                            >
                                {!item.avatarUrl ? getInitial(item.name) : null}
                            </Avatar>
                            <span className="whitespace-nowrap font-normal leading-none text-[var(--color-text-text-primary,var(--app-text))]">
                                {item.name}
                            </span>
                        </div>
                    </div>
                ))}
            </div>
        </div>
    );

    return (
        <Popover
            mode="controlled"
            opened={open}
            onOpenChange={setOpen}
            content={popoverContent}
            position="bottom-start"
            offset={8}
            floatingStrategy="fixed"
            flip
            withinPortal
            zIndex={1200}
        >
            <button
                ref={triggerRef}
                onKeyDownCapture={dismissOnEscape}
                type="button"
                aria-label={ariaLabel}
                aria-expanded={open}
                className={`inline-flex min-w-0 max-w-full items-center gap-1 overflow-hidden rounded-full bg-transparent p-0 text-left !outline-none transition-opacity hover:opacity-90 focus:!outline-none focus-visible:!outline focus-visible:!outline-2 focus-visible:!outline-offset-2 focus-visible:!outline-[var(--color-text-text-primary)]${className ? ` ${className}` : ''}`}
                onClick={(event) => {
                    event.stopPropagation();
                    setOpen((value) => !value);
                }}
            >
                {content}
            </button>
        </Popover>
    );
}
