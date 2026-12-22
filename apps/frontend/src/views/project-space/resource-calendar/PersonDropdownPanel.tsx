/**
 * @file src/views/project-space/resource-calendar/PersonDropdownPanel.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 看板人员格的就近下拉面板外壳（@gate/popover 受控模式），未排期与 BUG 列表共用，被 SchedulePersonRow.tsx 引用。
 * @owner totoro-wbe wick-fe
 */
import { useEffect, useRef, type ReactElement, type ReactNode } from 'react';
import { Popover } from '@gate/popover';
import { IconX } from '@/ui/icons';
import './PersonDropdownPanel.css';

/** 打开面板的入口按钮带上同一 scopeId，点击入口由入口自己切换，不算面板外点击。 */
export const PERSON_PANEL_TRIGGER_ATTR = 'data-person-panel-trigger';

interface PersonDropdownPanelProps {
    scopeId: string;
    open: boolean;
    onClose: () => void;
    title: string;
    count: number;
    /** 面板定位锚点：人员格内容区，面板左缘与人员格对齐 */
    anchor: ReactElement;
    children: ReactNode;
}

function isDetailDrawerOpen() {
    return document.querySelector('[data-right-drawer-content]') !== null;
}

/**
 * 列表面板与详情抽屉并存：抽屉打开期间，点抽屉或看板、按 Esc 都只作用于抽屉，面板保留；
 * 没有抽屉时按常规下拉面板处理，点外部或 Esc 收起。层级低于详情抽屉，重叠时不遮挡抽屉。
 */
export function PersonDropdownPanel({ scopeId, open, onClose, title, count, anchor, children }: PersonDropdownPanelProps) {
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;

    useEffect(() => {
        if (!open) return;
        const handlePointerDown = (event: PointerEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest('.resource-calendar-person-panel')) return;
            if (target?.closest(`[${PERSON_PANEL_TRIGGER_ATTR}="${CSS.escape(scopeId)}"]`)) return;
            if (isDetailDrawerOpen()) return;
            onCloseRef.current();
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.defaultPrevented || isDetailDrawerOpen()) return;
            onCloseRef.current();
        };
        document.addEventListener('pointerdown', handlePointerDown, true);
        document.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('pointerdown', handlePointerDown, true);
            document.removeEventListener('keydown', handleKeyDown);
        };
    }, [open, scopeId]);

    return (
        <Popover
            mode="controlled"
            opened={open}
            position="bottom-start"
            offset={8}
            withinPortal
            // 详情抽屉内容层约 1003：面板在看板之上、抽屉之下
            zIndex={1001}
            content={(
                <section
                    className="resource-calendar-person-panel"
                    aria-label={title}
                    // 面板经 Portal 渲染，React 事件仍会冒泡到看板，避免被当成看板空白点击收起抽屉
                    onMouseDown={(event) => event.stopPropagation()}
                    onClick={(event) => event.stopPropagation()}
                >
                    <header className="resource-calendar-person-panel-header">
                        <span className="resource-calendar-person-panel-heading">
                            <span className="resource-calendar-person-panel-name">{title}</span>
                            <span className="resource-calendar-person-panel-count">{count}</span>
                        </span>
                        <button type="button" className="resource-calendar-person-panel-close" aria-label="收起列表" onClick={onClose}>
                            <IconX size={14} stroke={1.5} aria-hidden />
                        </button>
                    </header>
                    <div className="resource-calendar-person-panel-list">{children}</div>
                </section>
            )}
        >
            {anchor}
        </Popover>
    );
}
