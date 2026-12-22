import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import { useState } from 'react';
import { localizeAgentBugSubtitle } from './agentBugDisplay';

type EntityListBlockProps = {
    items: AgentEntityListItem[];
    onOpen: (item: AgentEntityListItem) => void;
};

function RequirementEntityIcon() {
    return (
        <svg
            width="32"
            height="32"
            viewBox="0 0 32 32"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            aria-hidden
        >
            <rect
                width="32"
                height="32"
                rx="8"
                fill="#1C429E"
                fillOpacity="0.15"
            />
            <path
                d="M18.0168 8.17033C18.1838 8.18648 18.3414 8.2583 18.4635 8.37541L20.4077 10.239L22.3527 12.1034C22.5001 12.2449 22.5838 12.4403 22.5838 12.6446V23.0833C22.5838 23.4975 22.2477 23.8336 21.8335 23.8336H10.1668C9.75262 23.8336 9.4165 23.4975 9.4165 23.0833V8.91659C9.4165 8.50237 9.75262 8.16626 10.1668 8.16626H17.9443L18.0168 8.17033ZM10.9172 22.3329H21.0832V12.9636L19.3701 11.3222L17.644 9.66691H10.9172V22.3329ZM17.3047 18.0792H12.6668V16.5785H17.3047V18.0792ZM19.1593 14.8183H12.6668V13.3176H19.1593V14.8183Z"
                fill="#1C429E"
            />
        </svg>
    );
}

function BugEntityIcon() {
    return (
        <svg
            width="32"
            height="32"
            viewBox="0 0 32 32"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            aria-hidden
        >
            <rect width="32" height="32" rx="8" fill="#DE9D12" fillOpacity="0.15" />
            <path
                d="M13.3664 13.1664C14.0107 13.1664 14.5334 13.6891 14.5334 14.3334C14.5334 14.9777 14.0107 15.5004 13.3664 15.5004C12.7221 15.5003 12.2002 14.9777 12.2002 14.3334C12.2002 13.6891 12.7221 13.1665 13.3664 13.1664Z"
                fill="#DE9D12"
            />
            <path
                d="M18.6333 13.1664C19.2776 13.1665 19.7995 13.6891 19.7995 14.3334C19.7995 14.9777 19.2776 15.5003 18.6333 15.5004C17.989 15.5004 17.4663 14.9777 17.4663 14.3334C17.4663 13.6891 17.989 13.1664 18.6333 13.1664Z"
                fill="#DE9D12"
            />
            <path
                d="M15.9998 7.66675C20.6022 7.66675 24.3332 11.3977 24.3332 16.0001C24.3332 20.6025 20.6022 24.3334 15.9998 24.3334C11.3975 24.3334 7.6665 20.6025 7.6665 16.0001C7.6665 11.3977 11.3975 7.66675 15.9998 7.66675ZM15.9998 9.16659C12.2259 9.16659 9.16634 12.2261 9.16634 16.0001C9.16634 19.774 12.2259 22.8336 15.9998 22.8336C19.7738 22.8336 22.8333 19.774 22.8333 16.0001C22.8333 12.2261 19.7738 9.16659 15.9998 9.16659Z"
                fill="#DE9D12"
            />
            <path
                d="M12.4574 20.1396C12.7792 20.4002 13.2513 20.3507 13.512 20.0289C14.7934 18.448 17.2056 18.4479 18.4868 20.0289C18.7476 20.3506 19.2197 20.4002 19.5415 20.1396C19.8631 19.8788 19.9128 19.4066 19.6522 19.0849C17.7706 16.7628 14.2283 16.7629 12.3467 19.0849C12.086 19.4067 12.1355 19.8788 12.4574 20.1396Z"
                fill="#DE9D12"
            />
        </svg>
    );
}

/** Design asset: icon_chevron_right_small.svg. */
function EntityChevronRightIcon() {
    return (
        <svg
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            className="flex-none"
            aria-hidden
        >
            <path
                d="M12.5429 7.57558C12.7772 7.80989 12.7772 8.19016 12.5429 8.42448L8.18239 12.785L7.3335 11.9361L11.2695 8.00003L7.3335 4.06398L8.18239 3.21509L12.5429 7.57558Z"
                fill="#A0A3A7"
            />
        </svg>
    );
}

/** Design asset: suffix.svg. The expanded state rotates the down chevron upward. */
function EntityListToggleIcon({ expanded }: { expanded: boolean }) {
    return (
        <svg
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            className={`flex-none transition-transform ${expanded ? 'rotate-180' : ''}`}
            aria-hidden
        >
            <path
                d="M2.66662 5.51562L3.51552 4.66672L7.90777 9.05898L12.3 4.66672L13.1489 5.51562L8.33222 10.3323C8.09791 10.5666 7.71764 10.5666 7.48332 10.3323L2.66662 5.51562Z"
                fill="#84888C"
            />
        </svg>
    );
}

/** AI 文案下方的受控实体列表；跳转目标只来自 MCP 稳定 ID。 */
export function EntityListBlock({ items, onOpen }: EntityListBlockProps) {
    const [expanded, setExpanded] = useState(false);
    if (items.length === 0) return null;

    const canCollapse = items.length > 3;
    const visibleItems = canCollapse && !expanded ? items.slice(0, 3) : items;

    return (
        <div className="mt-2 flex flex-col">
            <div className="flex flex-col gap-2">
                {visibleItems.map((item) => {
                    const isBug = item.type === 'bug';
                    const subtitle =
                        isBug && item.subtitle
                            ? localizeAgentBugSubtitle(item.subtitle)
                            : item.subtitle;
                    const metadata = subtitle
                        ?.split('·')
                        .map((value) => value.trim())
                        .filter(Boolean);
                    return (
                        <button
                            key={`${item.type}:${item.id}`}
                            type="button"
                            onClick={() => onOpen(item)}
                            className="group flex min-h-[57px] w-full items-center gap-2 rounded-lg border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-3 py-2 text-left"
                            title={`打开${isBug ? ' Bug' : '需求'}：${item.title}`}
                        >
                            <span className="flex size-8 flex-none items-center justify-center">
                                {isBug ? <BugEntityIcon /> : <RequirementEntityIcon />}
                            </span>
                            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                                <span className="block truncate text-[14px] font-medium leading-[130%] text-[var(--app-text)] group-hover:text-[var(--color-link-default,#0068ff)]">
                                    {item.title}
                                </span>
                                {metadata && metadata.length > 0 ? (
                                    <span className="flex min-w-0 items-center gap-1 overflow-hidden">
                                        {metadata.map((value, index) => (
                                            <span
                                                key={`${index}:${value}`}
                                                className="block max-w-full flex-none truncate rounded-[2px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] text-[12px] font-normal leading-[16px] text-[var(--color-text-secondary,var(--app-text-muted))]"
                                            >
                                                {value}
                                            </span>
                                        ))}
                                    </span>
                                ) : null}
                            </span>
                            <EntityChevronRightIcon />
                        </button>
                    );
                })}
            </div>
            {canCollapse ? (
                <button
                    type="button"
                    aria-expanded={expanded}
                    onClick={() => setExpanded((value) => !value)}
                    className="mt-3 flex w-full items-center justify-center gap-1 border-0 bg-transparent text-[12px] font-normal leading-[130%] text-[#84888C]"
                >
                    {expanded ? '收起' : `展开全部（共 ${items.length} 条）`}
                    <EntityListToggleIcon expanded={expanded} />
                </button>
            ) : null}
        </div>
    );
}
