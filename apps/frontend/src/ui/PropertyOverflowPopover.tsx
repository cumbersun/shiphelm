import { useEffect, useRef, useState, type ReactElement, type ReactNode, type RefObject } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { IconX } from './icons';
import './propertyDisplay.css';

/** Hover preview does not steal focus; click/keyboard opening retains normal popover focus. */
export function PropertyOverflowPopover({ label, children, content, passive = false, disabled = false, className = '', hoverTargetRef }: {
    hoverTargetRef?: RefObject<HTMLElement>;
    label: string; children: ReactElement; content: ReactNode; passive?: boolean; disabled?: boolean; className?: string;
}) {
    const [open, setOpen] = useState(false);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const hover = useRef(false);
    const anchor = useRef<HTMLSpanElement>(null);
    const panel = useRef<HTMLDivElement>(null);
    const clear = () => clearTimeout(timer.current);
    const close = () => { clear(); setOpen(false); };
    const enter = () => {
        clear();
        if (!disabled) timer.current = setTimeout(() => { hover.current = true; setOpen(true); }, 180);
    };
    const leave = () => {
        clear();
        if (hover.current) timer.current = setTimeout(() => setOpen(false), 160);
    };
    useEffect(() => {
        const target = hoverTargetRef?.current;
        if (!target || disabled) return;
        const onClick = (event: MouseEvent) => {
            if (event.target instanceof Node && !anchor.current?.contains(event.target)) close();
        };
        target.addEventListener('mouseenter', enter);
        target.addEventListener('mouseleave', leave);
        target.addEventListener('click', onClick);
        return () => {
            target.removeEventListener('mouseenter', enter);
            target.removeEventListener('mouseleave', leave);
            target.removeEventListener('click', onClick);
            clearTimeout(timer.current);
        };
    }, [hoverTargetRef, disabled]);
    useEffect(() => () => clearTimeout(timer.current), []);
    useEffect(() => { if (disabled) { clearTimeout(timer.current); setOpen(false); } }, [disabled]);
    useEffect(() => {
        if (!passive || disabled) return;
        const owner = anchor.current?.closest<HTMLElement>('button, [role="button"]');
        const focus = () => { hover.current = true; setOpen(true); };
        const blur = (event: FocusEvent) => {
            if (event.relatedTarget instanceof Node && panel.current?.contains(event.relatedTarget)) return;
            clearTimeout(timer.current); setOpen(false);
        };
        owner?.addEventListener('focus', focus);
        owner?.addEventListener('blur', blur);
        return () => { owner?.removeEventListener('focus', focus); owner?.removeEventListener('blur', blur); };
    }, [passive, disabled]);
    return <Popover.Root open={open && !disabled} onOpenChange={setOpen}>
        <span ref={anchor} data-preview-open={open && !disabled} className={`property-overflow-trigger inline-flex min-w-0 ${className}`} onMouseEnter={hoverTargetRef ? undefined : enter} onMouseLeave={hoverTargetRef ? undefined : leave}
            onFocusCapture={event => {
                if (!passive || disabled || !event.currentTarget.contains(event.target)) return;
                clear(); hover.current = true; setOpen(true);
            }}
            onBlurCapture={event => {
                if (!passive || !event.currentTarget.contains(event.target)) return;
                if (event.relatedTarget instanceof Node && (event.currentTarget.contains(event.relatedTarget) || panel.current?.contains(event.relatedTarget))) return;
                close();
            }}
            onClickCapture={event => {
                if (!event.currentTarget.contains(event.target as Node)) return;
                clear();
                if (passive) { setOpen(false); return; }
                if (hover.current && open) {
                    event.preventDefault(); event.stopPropagation();
                    panel.current?.querySelector<HTMLButtonElement>('button')?.focus();
                }
                hover.current = false;
            }}>
            {passive ? <Popover.Anchor asChild>{children}</Popover.Anchor> : <Popover.Trigger asChild>{children}</Popover.Trigger>}
        </span>
        <Popover.Portal><Popover.Content ref={panel} className="property-overflow-popup" side="bottom" align="start" sideOffset={6} collisionPadding={16}
            aria-label={label} onMouseEnter={clear} onMouseLeave={leave}
            onFocusOutside={event => {
                const target = event.target;
                const owner = anchor.current?.closest<HTMLElement>('button, [role="button"]');
                if (target instanceof Node && (anchor.current?.contains(target) || owner?.contains(target))) event.preventDefault();
            }}
            onOpenAutoFocus={event => { if (hover.current || passive) event.preventDefault(); }}
            onCloseAutoFocus={event => { if (hover.current || passive) event.preventDefault(); }}
            onClick={event => event.stopPropagation()} onEscapeKeyDown={event => { event.stopPropagation(); close(); }}>
            <div className="property-overflow-heading"><span>{label}</span><Popover.Close asChild><button type="button" aria-label={`关闭${label.split(' · ')[0]}浮层`}><IconX size={14} stroke={1.5} aria-hidden /></button></Popover.Close></div>
            {content}
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
