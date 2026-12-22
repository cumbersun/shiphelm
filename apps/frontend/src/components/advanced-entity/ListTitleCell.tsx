import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Tooltip, showNotification } from '@gate/gate-ui';
import { IconCheck, IconCopy } from '@/ui/icons';
import { copyText } from '@/utils/clipboard';
import { isPlainLeftClick } from '@/utils/linkClick';
import './RequirementToolbarSummary.css';

/** 悬停一会儿才显示完整标题，划过列表时不频繁弹出。 */
const TITLE_TOOLTIP_OPEN_DELAY = 1200;

export type ListTitleCellProps = {
    title: string;
    href?: string;
    entityLabel?: string;
    icon?: ReactNode;
    /** Omit to preserve the containing row's ordinary click handler. */
    onOpen?: () => void;
    disabled?: boolean;
    actionLabel?: string;
    tooltipZIndex?: number;
};

/** Shared title presentation; URLs and opening behavior remain owned by each page. */
export function ListTitleCell({ title, href, entityLabel = '', icon, onOpen, disabled, actionLabel, tooltipZIndex = 1400 }: ListTitleCellProps) {
    const textRef = useRef<HTMLSpanElement>(null);
    const linkRef = useRef<HTMLAnchorElement & HTMLButtonElement>(null);
    const [overflowing, setOverflowing] = useState(false);
    const [opened, setOpened] = useState(false);
    const [copied, setCopied] = useState(false);
    const openTimer = useRef<ReturnType<typeof setTimeout>>();
    const closeTimer = useRef<ReturnType<typeof setTimeout>>();
    const copiedTimer = useRef<ReturnType<typeof setTimeout>>();
    const request = useRef(0);

    useLayoutEffect(() => {
        const text = textRef.current;
        if (!text) return;
        const measure = () => setOverflowing(text.scrollWidth > text.clientWidth + 1);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(text);
        return () => observer.disconnect();
    }, [title]);

    useEffect(() => {
        setOpened(false);
        setCopied(false);
        return () => {
            request.current += 1;
            clearTimeout(openTimer.current);
            clearTimeout(closeTimer.current);
            clearTimeout(copiedTimer.current);
        };
    }, [title, href]);

    const openTitle = () => {
        clearTimeout(openTimer.current);
        clearTimeout(closeTimer.current);
        setOpened(true);
    };
    const hoverTitle = () => {
        clearTimeout(closeTimer.current);
        if (opened) return;
        clearTimeout(openTimer.current);
        openTimer.current = setTimeout(() => setOpened(true), TITLE_TOOLTIP_OPEN_DELAY);
    };
    const closeTitle = () => {
        clearTimeout(openTimer.current);
        clearTimeout(closeTimer.current);
        closeTimer.current = setTimeout(() => {
            if (document.activeElement !== linkRef.current) setOpened(false);
        }, 100);
    };
    const handleCopy = async () => {
        if (!href) return;
        const requestId = ++request.current;
        const ok = await copyText(new URL(href, window.location.origin).href);
        if (requestId !== request.current) return;
        clearTimeout(copiedTimer.current);
        setCopied(ok);
        if (ok) copiedTimer.current = setTimeout(() => setCopied(false), 2000);
        else showNotification({ type: 'error', message: '链接复制失败，请重试' });
    };

    const Trigger = href ? 'a' : 'button';
    return <span className="group/requirement-title flex min-w-0 items-center gap-1 text-[13px] font-normal">
        <Tooltip
            label={<span onMouseEnter={openTitle} onMouseLeave={closeTitle} onClick={(event) => event.stopPropagation()}>{title}</span>}
            disabled={!overflowing}
            opened={overflowing && opened}
            events={{ hover: false, focus: false }}
            position="bottom-start"
            multiline
            zIndex={tooltipZIndex}
            classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}
        >
            <Trigger ref={linkRef} href={href} type={href ? undefined : "button"} disabled={disabled} aria-label={actionLabel}
                data-title-overflow={overflowing || undefined}
                className="flex min-w-0 items-center gap-2 rounded border-0 bg-transparent p-0 text-left font-normal cursor-pointer disabled:cursor-default !text-inherit no-underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-primary)]"
                onMouseEnter={hoverTitle} onMouseLeave={closeTitle}
                onFocus={openTitle} onBlur={closeTitle}
                onKeyDown={(event) => {
                    if (event.key === 'Escape') clearTimeout(openTimer.current);
                    if (event.key === 'Escape' && opened && overflowing) {
                        event.preventDefault();
                        event.stopPropagation();
                        setOpened(false);
                    }
                }}
                onClick={(event) => {
                    clearTimeout(openTimer.current);
                    setOpened(false);
                    // Plain clicks (including Enter) retain the row's detail drawer.
                    if (isPlainLeftClick(event)) {
                        if (href) event.preventDefault();
                        if (onOpen) { event.stopPropagation(); onOpen(); }
                    } else event.stopPropagation();
                }}
                onAuxClick={(event) => event.stopPropagation()}
            >
                {icon && <span className="inline-flex shrink-0 text-[var(--color-text-text-secondary)]" aria-hidden>{icon}</span>}
                <span ref={textRef} className="min-w-0 truncate">{title}</span>
            </Trigger>
        </Tooltip>
        {href && <button type="button" aria-label={`复制${entityLabel}链接：${title}`}
            title={copied ? '已复制链接' : `复制${entityLabel}链接`}
            className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded border-0 bg-transparent text-[var(--color-text-text-secondary)] hover:bg-[var(--gui-button-secondary-bg)] hover:text-[var(--color-text-text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-primary)] transition-opacity duration-150 motion-reduce:transition-none ${copied ? 'opacity-100' : 'opacity-0 group-hover/requirement-title:opacity-100 group-focus-within/requirement-title:opacity-100'}`}
            onClick={(event) => { event.stopPropagation(); clearTimeout(openTimer.current); setOpened(false); void handleCopy(); }}
            onAuxClick={(event) => event.stopPropagation()}
        >
            {copied ? <IconCheck size={14} stroke={1.5} aria-hidden /> : <IconCopy size={14} stroke={1.5} aria-hidden />}
        </button>}
        <span className="sr-only" role="status">{copied ? `已复制${entityLabel}链接` : ''}</span>
    </span>;
}
