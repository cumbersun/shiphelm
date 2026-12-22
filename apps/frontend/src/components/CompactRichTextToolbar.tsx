import { useEffect, useRef } from 'react';
import { createToolbar, type IDomEditor } from '@wangeditor/editor';

const PRIMARY_GROUPS = [
    ['undo', 'redo'],
    ['headerSelect'],
    ['bold', 'italic'],
    ['bulletedList', 'numberedList'],
    ['insertLink', 'uploadImage'],
];
const FORMAT_KEYS = ['underline', 'through', 'color', 'bgColor', 'clearStyle'];
const INSERT_KEYS = ['blockquote', 'codeBlock', 'divider', 'insertTable', 'todo'];
const MORE_KEY = 'group-description-more';
const MORE_ICON = '<svg viewBox="0 0 16 16"><circle cx="3" cy="8" r="1.25"/><circle cx="8" cy="8" r="1.25"/><circle cx="13" cy="8" r="1.25"/></svg>';

/**
 * WangEditor owns its commands and selection handling. Only move its existing menu
 * elements between the primary row and More; resizing must not recreate the editor,
 * its command instances, undo history or an in-flight image upload.
 */
export function CompactRichTextToolbar({ editor, toolbarKeys, onError }: {
    editor: IDomEditor | null;
    toolbarKeys: string[];
    onError?: () => void;
}) {
    const rootRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const root = rootRef.current;
        if (!root || !editor) return;
        const registered = new Set(editor.getAllMenuKeys());
        const keys = [...new Set(toolbarKeys.filter((key) => registered.has(key)))];
        if (keys.length === 0) return;
        // The vendor marks its host as initialized until the editor is destroyed.
        // A fresh host allows a capability change without destroying the editor.
        const host = document.createElement('div');
        root.appendChild(host);
        const toolbar = createToolbar({
            editor,
            selector: host,
            config: { toolbarKeys: [{ key: MORE_KEY, title: '更多编辑工具', iconSvg: MORE_ICON, menuKeys: keys }] },
        });
        let disposed = false;
        let cleanup = () => {};

        // The vendor registers its menu elements in a microtask after construction.
        void Promise.resolve().then(() => {
            if (disposed) {
                editor.off('change', toolbar.changeToolbarState);
                toolbar.changeToolbarState.cancel();
                toolbar.destroy();
                return;
            }
            const bar = root.querySelector<HTMLElement>('.w-e-toolbar')!;
            const more = root.querySelector<HTMLButtonElement>(`[data-menu-key="${MORE_KEY}"]`)!;
            const group = more.parentElement!;
            const panel = group.querySelector<HTMLElement>('.w-e-bar-item-menus-container')!;
            const items = new Map(keys.map((key) => [key, panel.querySelector<HTMLButtonElement>(`[data-menu-key="${key}"]`)!.parentElement!]));
            const menus = toolbar.getMenus();
            for (const menu of Object.values(menus)) {
                const execute = menu.exec.bind(menu);
                menu.exec = (...args: Parameters<typeof execute>) => {
                    try { execute(...args); }
                    catch (error) { if (onError) onError(); else throw error; }
                };
            }
            bar.setAttribute('role', 'toolbar');
            bar.setAttribute('aria-label', '文本编辑工具');
            more.setAttribute('aria-label', '更多编辑工具');
            panel.id = `${editor.id}-more-tools`;
            more.setAttribute('aria-controls', panel.id);
            panel.setAttribute('role', 'group');
            panel.setAttribute('aria-label', '更多编辑工具');
            panel.classList.add('rte-more-panel');
            let open = false;
            const setOpen = (next: boolean) => {
                open = next;
                more.setAttribute('aria-expanded', String(next));
                panel.hidden = !next;
                panel.style.display = next ? 'block' : 'none';
            };
            setOpen(false);

            const setAttribute = (element: Element, name: string, value: string) => {
                if (element.getAttribute(name) !== value) element.setAttribute(name, value);
            };
            const syncState = () => {
                for (const [key, item] of items) {
                    const button = item.querySelector<HTMLButtonElement>(':scope > button')!;
                    setAttribute(button, 'aria-label', menus[key].title);
                    setAttribute(button, 'aria-disabled', String(button.classList.contains('disabled')));
                    if (['bold', 'italic', 'underline', 'through', 'bulletedList', 'numberedList', 'todo', 'blockquote'].includes(key)) {
                        setAttribute(button, 'aria-pressed', String(button.classList.contains('active')));
                    }
                }
                // More can still reveal temporarily unavailable tools; read-only stays disabled.
                if (more.disabled !== editor.isDisabled()) more.disabled = editor.isDisabled();
                if (more.disabled && open) setOpen(false);
            };
            const stateObserver = new MutationObserver(syncState);
            stateObserver.observe(bar, { subtree: true, attributes: true, attributeFilter: ['class'] });
            syncState();

            const otherKeys = keys.filter((key) => ![...PRIMARY_GROUPS.flat(), ...FORMAT_KEYS, ...INSERT_KEYS].includes(key));
            const orderedKeys: string[] = [];
            const starts = new Set<string>();
            for (const candidates of [...PRIMARY_GROUPS, FORMAT_KEYS, INSERT_KEYS, otherKeys]) {
                const available = candidates.filter((key) => items.has(key));
                if (!available.length) continue;
                if (orderedKeys.length) starts.add(available[0]);
                orderedKeys.push(...available);
            }
            // Measure each native button in its compact, icon-only form once.
            // Dropdown tools include a chevron and are wider than ordinary icons.
            for (const key of orderedKeys) {
                const item = items.get(key)!;
                item.setAttribute('data-rte-primary', 'true');
                bar.insertBefore(item, group);
            }
            const widths = new Map(orderedKeys.map((key) => {
                const button = items.get(key)!.querySelector<HTMLButtonElement>(':scope > button')!;
                const fallback = key === 'headerSelect' ? 72 : button.querySelectorAll(':scope > svg').length > 1 ? 42 : 28;
                return [key, button.getBoundingClientRect().width || fallback];
            }));
            const costs = orderedKeys.map((key, index) => widths.get(key)! + (index === 0 ? 0 : starts.has(key) ? 8 : 2));
            const totalWidth = costs.reduce((sum, cost) => sum + cost, 0);
            let previousLayout: string | undefined;
            const layout = () => {
                const availableWidth = (root.clientWidth || 800) - 12; // toolbar padding
                // Reserve More (28px + 8px gap) only when not all tools fit.
                let remaining = totalWidth <= availableWidth ? availableWidth : availableWidth - 36;
                const primary: string[] = [];
                for (let index = 0; index < orderedKeys.length; index++) {
                    if (costs[index] > remaining) break;
                    remaining -= costs[index];
                    primary.push(orderedKeys[index]);
                }
                const signature = primary.join(',');
                if (signature === previousLayout) return;
                previousLayout = signature;
                setOpen(false);
                editor.hidePanelOrModal();
                for (const label of panel.querySelectorAll('.rte-more-label')) label.remove();
                for (const [key, item] of items) {
                    item.removeAttribute('data-rte-primary');
                    item.removeAttribute('data-rte-group-start');
                    if (!primary.includes(key)) panel.appendChild(item);
                }
                for (const key of primary) {
                    const item = items.get(key)!;
                    item.setAttribute('data-rte-primary', 'true');
                    if (starts.has(key)) item.setAttribute('data-rte-group-start', 'true');
                    bar.insertBefore(item, group);
                }
                const overflow = keys.filter((key) => !primary.includes(key));
                const appendSection = (title: string, section: string[]) => {
                    const available = section.filter((key) => overflow.includes(key));
                    if (!available.length) return;
                    const label = document.createElement('div');
                    label.className = 'rte-more-label';
                    label.textContent = title;
                    panel.appendChild(label);
                    for (const key of available) panel.appendChild(items.get(key)!);
                };
                appendSection('常用操作', PRIMARY_GROUPS.flat());
                appendSection('文字格式', FORMAT_KEYS);
                appendSection('插入内容', INSERT_KEYS);
                appendSection('其他操作', otherKeys);
                group.hidden = overflow.length === 0;
            };
            const resizeObserver = new ResizeObserver(layout);
            resizeObserver.observe(root);
            layout();

            const onClick = (event: MouseEvent) => {
                const button = (event.target as Element).closest<HTMLButtonElement>('button[data-menu-key]');
                if (!button) return;
                if (button === more) {
                    if (!editor.isDisabled()) setOpen(!open);
                    return;
                }
                if (button.classList.contains('disabled')) return;
                const menu = menus[button.dataset.menuKey!];
                // Color/table panels stay inside More; simple commands close it.
                if (panel.contains(button) && menu && !('showDropPanel' in menu) && menu.tag !== 'select') setOpen(false);
            };
            const onOutside = (event: Event) => {
                if (!root.contains(event.target as Node)) setOpen(false);
            };
            const onKeyDown = (event: KeyboardEvent) => {
                if (event.key === 'Escape' && open) {
                    event.preventDefault(); event.stopPropagation();
                    editor.hidePanelOrModal(); setOpen(false); more.focus();
                } else if (event.key === 'ArrowDown' && event.target === more) {
                    event.preventDefault(); setOpen(true);
                    panel.querySelector<HTMLButtonElement>('button:not(.disabled)')?.focus();
                } else if (open && ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key) && (event.target as Element).matches('button[data-menu-key]')) {
                    const buttons = Array.from(panel.querySelectorAll<HTMLButtonElement>('.w-e-bar-item > button:not(.disabled)'));
                    if (!buttons.length) return;
                    const index = buttons.indexOf(event.target as HTMLButtonElement);
                    const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1
                        : (index + (event.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length;
                    event.preventDefault(); buttons[next].focus();
                }
            };
            root.addEventListener('click', onClick);
            // Mouse clicks keep the caret in the editable sibling. Esc must still
            // close More first, rather than reaching the surrounding detail drawer.
            const editorContainer = root.closest('.rte-autogrow') ?? root;
            editorContainer.addEventListener('keydown', onKeyDown as EventListener);
            document.addEventListener('mousedown', onOutside);
            document.addEventListener('focusin', onOutside);
            cleanup = () => {
                stateObserver.disconnect(); resizeObserver.disconnect();
                root.removeEventListener('click', onClick);
                editorContainer.removeEventListener('keydown', onKeyDown as EventListener);
                document.removeEventListener('mousedown', onOutside);
                document.removeEventListener('focusin', onOutside);
            };
        }).catch(() => {
            if (!disposed) onError?.();
        });
        return () => {
            disposed = true;
            cleanup();
            editor.off('change', toolbar.changeToolbarState);
            toolbar.changeToolbarState.cancel();
            toolbar.destroy();
            host.remove();
        };
    }, [editor, toolbarKeys, onError]);

    return <div ref={rootRef} className="rte-compact-toolbar" />;
}
