import { Fragment, useEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { PopupMenu, type PopupMenuContentProps } from '../PopupMenu';
import { IconCopy, IconDots, IconLink, IconMaximize, IconMinimize, IconX } from '../icons';
import './style.css';

type Action = { onClick: () => void; label?: string; disabled?: boolean };

export type DetailHeaderActionsProps = {
    copy?: Action;
    fullscreen?: { expanded: boolean; onToggle: () => void };
    more?: {
        items: NonNullable<PopupMenuContentProps['menu']>;
        label?: string;
        disabled?: boolean;
        onOpenChange?: (open: boolean) => void;
        contentProps?: Omit<PopupMenuContentProps, 'menu'>;
    };
    beforeClose?: ReactNode;
    /** Always visible, immediately before close, including compact headers. */
    propertiesToggle?: ReactNode;
    /** Compact headers move optional tools into the menu without losing their callbacks. */
    overflowItems?: NonNullable<PopupMenuContentProps['menu']>;
    numberCopy?: Action;
    close: Action & { label: string };
};

/** 仅呈现通用操作；菜单权限、链接、路由和业务状态由调用方维护。 */
export function DetailHeaderActions({ copy, fullscreen, more, beforeClose, close, overflowItems, numberCopy, propertiesToggle }: DetailHeaderActionsProps) {
    const root = useRef<HTMLDivElement>(null);
    const [compact, setCompact] = useState(false);
    const [menuOpen, setMenuOpen] = useState(false);
    useEffect(() => {
        const header = root.current?.closest('[data-detail-header]');
        if (!header) return;
        const update = () => { const width = header.getBoundingClientRect().width; setCompact(width > 0 && width <= 520); };
        update();
        const observer = new ResizeObserver(update);
        observer.observe(header);
        return () => observer.disconnect();
    }, []);
    const menuItems = compact ? [
        ...(numberCopy ? [{ key: 'header-number', label: numberCopy.label ?? '复制编号', onClick: numberCopy.onClick, disabled: numberCopy.disabled, icon: <IconCopy size={14} aria-hidden /> }] : []),
        ...(copy ? [{ key: 'header-copy', label: copy.label ?? '复制链接', onClick: copy.onClick, disabled: copy.disabled, icon: <IconLink size={14} aria-hidden /> }] : []),
        ...(fullscreen ? [{ key: 'header-fullscreen', label: fullscreen.expanded ? '取消全屏' : '全屏', onClick: fullscreen.onToggle, icon: fullscreen.expanded ? <IconMinimize size={14} aria-hidden /> : <IconMaximize size={14} aria-hidden /> }] : []),
        ...(overflowItems ?? []), ...(more?.items ?? []),
    ] : (more?.items ?? []);
    const actions: ReactElement[] = [];
    if (copy && !compact) {
        const label = copy.label ?? '复制链接';
        actions.push(<Tooltip key="copy" label={label} position="bottom">
            <button type="button" className="detail-header-actions-button" aria-label={label} disabled={copy.disabled} onClick={copy.onClick}>
                <IconLink size={14} stroke={2} aria-hidden />
            </button>
        </Tooltip>);
    }
    if (fullscreen && !compact) {
        const label = fullscreen.expanded ? '取消全屏' : '全屏';
        actions.push(<Tooltip key="fullscreen" label={label} position="bottom">
            <button type="button" className="detail-header-actions-button" aria-label={label} onClick={fullscreen.onToggle}>
                {fullscreen.expanded ? <IconMinimize size={14} stroke={2} aria-hidden /> : <IconMaximize size={14} stroke={2} aria-hidden />}
            </button>
        </Tooltip>);
    }
    if (menuItems.length > 0) {
        actions.push(<Tooltip key="more" label="更多" disabled={menuOpen} position="bottom"><span className="detail-header-actions-menu">
            <PopupMenu onOpenChange={open => { setMenuOpen(open); more?.onOpenChange?.(open); }} disabled={more?.disabled}>
            <PopupMenu.Trigger>
                <button type="button" className="detail-header-actions-button" aria-label={more?.label ?? '更多'} disabled={more?.disabled}>
                    <IconDots size={14} stroke={2} aria-hidden />
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content size="md" align="end" {...more?.contentProps} classNames={{ ...more?.contentProps?.classNames,
                content: `detail-header-menu ${more?.contentProps?.classNames?.content ?? ''}`,
                item: `detail-header-menu-item ${more?.contentProps?.classNames?.item ?? ''}`,
            }} menu={menuItems} />
            </PopupMenu>
        </span></Tooltip>);
    }
    return <div ref={root} data-number-overflow={numberCopy ? 'true' : undefined} className="detail-header-actions">
        {actions.length > 0 ? <div className="detail-header-actions-group">
            {actions.map((action, index) => <Fragment key={action.key}>
                {index > 0 ? <span className="detail-header-actions-separator" aria-hidden /> : null}
                {action}
            </Fragment>)}
        </div> : null}
        {compact && overflowItems?.length ? null : beforeClose}
        {propertiesToggle}
        <Tooltip label={close.label} position="bottom">
            <button type="button" className="detail-header-actions-button detail-header-actions-close" aria-label={close.label} disabled={close.disabled} onClick={close.onClick}>
                <IconX size={14} stroke={2} aria-hidden />
            </button>
        </Tooltip>
    </div>;
}
