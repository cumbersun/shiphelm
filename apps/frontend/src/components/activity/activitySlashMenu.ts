import { positionFloating, type FloatingMenuItem } from '@domternal/core';
import type { SlashCommandProps, SlashCommandRenderer } from '@domternal/extension-block-controls';
import { renderSlashIconElement, type ActivitySlashIconKind } from './activitySlashIcons';
import { bindActivityFloatingMenuScroll } from './activityFloatingMenuScroll';

const MIN_MENU_HEIGHT = 160;

type SlashSpec = {
    name: string;
    label: string;
    shortcut?: string;
    group: 'headings' | 'lists' | 'media' | 'blocks';
    icon: ActivitySlashIconKind;
    keywords: string[];
};

const slashSpecs: SlashSpec[] = [
    { name: 'heading-1', label: '标题 1', shortcut: '⌘⌥1', group: 'headings', icon: 'h1', keywords: ['h1', 'heading', '标题'] },
    { name: 'heading-2', label: '标题 2', shortcut: '⌘⌥2', group: 'headings', icon: 'h2', keywords: ['h2', 'heading', '标题'] },
    { name: 'heading-3', label: '标题 3', shortcut: '⌘⌥3', group: 'headings', icon: 'h3', keywords: ['h3', 'heading', '标题'] },
    { name: 'bullet-list', label: '无序列表', shortcut: '⌘⇧8', group: 'lists', icon: 'bullet', keywords: ['ul', 'bullet', '无序'] },
    { name: 'ordered-list', label: '有序列表', shortcut: '⌘⇧9', group: 'lists', icon: 'ordered', keywords: ['ol', 'ordered', '有序'] },
    { name: 'task-list', label: '检查清单', shortcut: '⌘⇧7', group: 'lists', icon: 'task', keywords: ['todo', 'task', '清单'] },
    { name: 'image', label: '插入媒体', group: 'media', icon: 'image', keywords: ['image', 'media', '图片', '媒体'] },
    { name: 'file', label: '附加文件', shortcut: '⌘⇧U', group: 'media', icon: 'file', keywords: ['file', 'attachment', '附件', '文件'] },
    { name: 'code-block', label: '代码块', shortcut: '⌘⇧\\', group: 'blocks', icon: 'code', keywords: ['code', '代码'] },
    { name: 'chart', label: '表格', group: 'blocks', icon: 'chart', keywords: ['chart', 'table', '图表', '表格'] },
    { name: 'blockquote', label: '引用', shortcut: '⌥⇧.', group: 'blocks', icon: 'quote', keywords: ['quote', '引用'] },
];

function headingIconLabel(kind: ActivitySlashIconKind) {
    if (kind === 'h1') return 'H1';
    if (kind === 'h2') return 'H2';
    if (kind === 'h3') return 'H3';
    return '';
}

/** Builds the Figma slash catalog, keeping default insert commands when they exist. */
export function buildActivitySlashItems(
    defaults: FloatingMenuItem[],
    openAttachmentPicker?: () => void,
    openMediaPicker?: () => void,
): FloatingMenuItem[] {
    const byName = new Map(defaults.map((item) => [item.name, item]));
    return slashSpecs.map((spec) => {
        const base = byName.get(spec.name);
        const openFilePicker = () => {
            openAttachmentPicker?.();
        };
        const openImagePicker = () => {
            (openMediaPicker ?? openAttachmentPicker)?.();
        };
        let command: FloatingMenuItem['command'] = base?.command ?? (() => undefined);
        if (spec.name === 'file') command = openFilePicker;
        if (spec.name === 'image') command = openImagePicker;
        if (spec.name === 'chart') {
            command = (editor) => {
                const chainable = editor as unknown as {
                    chain?: () => {
                        focus: () => {
                            insertTable: (options?: { rows?: number; cols?: number; withHeaderRow?: boolean }) => {
                                run: () => boolean;
                            };
                        };
                    };
                };
                chainable.chain?.().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run();
            };
        }
        return {
            ...base,
            name: spec.name,
            label: spec.label,
            description: undefined,
            shortcut: spec.shortcut,
            group: spec.group,
            keywords: spec.keywords,
            command,
        };
    });
}

function appendSlashIcon(button: HTMLElement, kind: ActivitySlashIconKind) {
    const heading = headingIconLabel(kind);
    if (heading) {
        const mark = document.createElement('span');
        mark.className = 'activity-slash-menu__heading-icon';
        mark.textContent = heading;
        button.append(mark);
        return;
    }
    const icon = renderSlashIconElement(kind);
    if (icon) {
        button.append(icon);
    }
}

/** Figma 1213:121974 slash menu: grouped rows, Figma icons, shortcut hints. */
export function createActivitySlashRenderer(): () => SlashCommandRenderer {
    return () => {
        let root: HTMLDivElement | null = null;
        let buttons: HTMLButtonElement[] = [];
        let items: FloatingMenuItem[] = [];
        let selectedIndex = 0;
        let runCommand: SlashCommandProps['command'] | null = null;
        let cleanupFloating: (() => void) | null = null;
        let cleanupMenuScroll: (() => void) | null = null;

        const highlight = (index: number, options?: { scroll?: boolean }) => {
            selectedIndex = index;
            buttons.forEach((button, buttonIndex) => {
                if (buttonIndex === index) button.setAttribute('data-selected', '');
                else button.removeAttribute('data-selected');
            });
            if (options?.scroll) {
                const selected = buttons[index];
                if (typeof selected?.scrollIntoView === 'function') {
                    selected.scrollIntoView({ block: 'nearest' });
                }
            }
        };

        const render = (props: SlashCommandProps) => {
            if (!root) return;
            runCommand = props.command;
            items = props.items;
            root.replaceChildren();
            buttons = [];
            if (items.length === 0) {
                const empty = document.createElement('div');
                empty.className = 'activity-slash-menu__empty';
                empty.textContent = '无匹配项';
                root.append(empty);
                return;
            }

            let lastGroup = '';
            items.forEach((item, index) => {
                const group = item.group ?? '';
                if (index > 0 && group && group !== lastGroup) {
                    const divider = document.createElement('div');
                    divider.className = 'activity-slash-menu__divider';
                    divider.setAttribute('aria-hidden', 'true');
                    root?.append(divider);
                }
                lastGroup = group;

                const spec = slashSpecs.find((entry) => entry.name === item.name);
                const button = document.createElement('button');
                button.type = 'button';
                button.className = 'activity-slash-menu__item';
                button.setAttribute('role', 'menuitem');
                button.tabIndex = -1;
                appendSlashIcon(button, spec?.icon ?? 'quote');

                const label = document.createElement('span');
                label.className = 'activity-slash-menu__label';
                label.textContent = item.label;
                button.append(label);

                if (item.shortcut) {
                    const shortcut = document.createElement('span');
                    shortcut.className = 'activity-slash-menu__shortcut';
                    shortcut.textContent = item.shortcut;
                    button.append(shortcut);
                }

                button.addEventListener('mousedown', (event) => {
                    event.preventDefault();
                });
                button.addEventListener('mouseenter', () => highlight(index));
                button.addEventListener('click', (event) => {
                    event.preventDefault();
                    runCommand?.(item);
                });
                buttons.push(button);
                root?.append(button);
            });
            highlight(Math.min(selectedIndex, buttons.length - 1), { scroll: true });
        };

        const reposition = (props: SlashCommandProps) => {
            if (!root) return;
            cleanupFloating?.();
            cleanupFloating = positionFloating({
                getBoundingClientRect: () => props.clientRect() ?? new DOMRect(),
            }, root, {
                placement: 'top-start',
                offsetValue: 4,
                constrainHeight: { minHeight: MIN_MENU_HEIGHT },
            });
        };

        return {
            onStart(props) {
                selectedIndex = 0;
                root = document.createElement('div');
                root.className = 'activity-slash-menu';
                root.setAttribute('role', 'menu');
                root.setAttribute('aria-label', '插入块');
                // Keep imperative editor menus in the owning drawer, just as
                // mention suggestions do, so selecting a block is not outside.
                const drawerContent = props.element.closest('[data-right-drawer-content]');
                (drawerContent ?? document.body).append(root);
                cleanupMenuScroll = bindActivityFloatingMenuScroll(root);
                render(props);
                reposition(props);
            },
            onUpdate(props) {
                render(props);
                reposition(props);
            },
            onExit() {
                cleanupFloating?.();
                cleanupFloating = null;
                cleanupMenuScroll?.();
                cleanupMenuScroll = null;
                root?.remove();
                root = null;
                buttons = [];
                items = [];
                selectedIndex = 0;
                runCommand = null;
            },
            onKeyDown(event) {
                if (!root || items.length === 0) return false;
                if (event.key === 'ArrowDown') {
                    highlight((selectedIndex + 1) % items.length, { scroll: true });
                    return true;
                }
                if (event.key === 'ArrowUp') {
                    highlight((selectedIndex - 1 + items.length) % items.length, { scroll: true });
                    return true;
                }
                if (event.key === 'Enter') {
                    const item = items[selectedIndex];
                    if (item) runCommand?.(item);
                    return true;
                }
                return false;
            },
        };
    };
}


