import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

/**
 * 脑图自定义右键菜单（照 qc-infra 脑图页 openNodeContextMenu：按节点类型列合法操作，子菜单整块替换主菜单）。
 * 渲染到 body，按实际高度贴回视口内；点外部 / Esc / 滚动关闭。
 */

export interface CaseMindContextItem {
    key: string;
    label: string;
    disabled?: boolean;
    /** 点击后替换为子菜单（带标题） */
    submenu?: { header: string; items: CaseMindContextItem[] };
    onClick?: () => void;
    /** 子菜单项的描边色（状态档） */
    color?: string;
    checked?: boolean;
}

export interface CaseMindContextMenuState {
    x: number;
    y: number;
    items: CaseMindContextItem[];
}

export function CaseMindContextMenu({ state, onClose }: { state: CaseMindContextMenuState | null; onClose: () => void }) {
    const ref = useRef<HTMLDivElement | null>(null);
    const [submenu, setSubmenu] = useState<CaseMindContextItem['submenu'] | null>(null);
    const [pos, setPos] = useState<{ left: number; top: number } | null>(null);

    useEffect(() => {
        setSubmenu(null);
        setPos(state ? { left: state.x, top: state.y } : null);
    }, [state]);

    useLayoutEffect(() => {
        const el = ref.current;
        if (!el || !state) return;
        const rect = el.getBoundingClientRect();
        const margin = 8;
        const left = Math.min(state.x, window.innerWidth - rect.width - margin);
        const top = Math.min(state.y, window.innerHeight - rect.height - margin);
        setPos({ left: Math.max(margin, left), top: Math.max(margin, top) });
    }, [state, submenu]);

    useEffect(() => {
        if (!state) return;
        const onDown = (event: MouseEvent) => {
            if (ref.current && !ref.current.contains(event.target as Node)) onClose();
        };
        const onKey = (event: KeyboardEvent) => {
            if (event.key === 'Escape') onClose();
        };
        document.addEventListener('mousedown', onDown, true);
        document.addEventListener('keydown', onKey, true);
        window.addEventListener('scroll', onClose, true);
        return () => {
            document.removeEventListener('mousedown', onDown, true);
            document.removeEventListener('keydown', onKey, true);
            window.removeEventListener('scroll', onClose, true);
        };
    }, [onClose, state]);

    if (!state || typeof document === 'undefined') return null;
    const items = submenu ? submenu.items : state.items;
    return createPortal(
        <div
            ref={ref}
            role="menu"
            className="fixed z-[1500] flex min-w-[200px] max-w-[320px] flex-col gap-0.5 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-1 shadow-[0_4px_14px_rgba(0,0,0,0.12)]"
            style={{ left: pos?.left ?? state.x, top: pos?.top ?? state.y, maxHeight: 'calc(100vh - 16px)', overflowY: 'auto' }}
            onContextMenu={(event) => event.preventDefault()}
        >
            {submenu ? (
                <div className="px-2 py-1 text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{submenu.header}</div>
            ) : null}
            {items.map((item) => (
                <button
                    key={item.key}
                    type="button"
                    role="menuitem"
                    disabled={item.disabled}
                    className="flex w-full cursor-pointer items-center gap-1 rounded-[6px] border-0 bg-transparent px-2 py-[5px] text-left text-[13px] text-[var(--color-text-text-primary,var(--app-text))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))] disabled:cursor-not-allowed disabled:opacity-40"
                    style={item.color ? { color: item.color } : undefined}
                    onClick={(event) => {
                        event.stopPropagation();
                        if (item.submenu) {
                            setSubmenu(item.submenu);
                            return;
                        }
                        onClose();
                        item.onClick?.();
                    }}
                >
                    <span className="min-w-0 flex-1 truncate">{item.label}</span>
                    {item.checked ? <span aria-hidden>✓</span> : null}
                </button>
            ))}
        </div>,
        document.body,
    );
}
