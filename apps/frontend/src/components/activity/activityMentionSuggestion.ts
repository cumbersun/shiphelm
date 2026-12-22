import { Extension, positionFloating } from '@domternal/core';
import type { NodeType } from '@domternal/pm/model';
import { Plugin, PluginKey, type EditorState } from '@domternal/pm/state';
import { Decoration, DecorationSet, type EditorView } from '@domternal/pm/view';
import type {
    MentionItem,
    MentionSuggestionProps,
    MentionSuggestionRenderer,
} from '@domternal/extension-mention';
import { bindActivityFloatingMenuScroll } from './activityFloatingMenuScroll';
import { ABEE_MENTION_USER_ID } from './activityAbeeMentionShared';

const MIN_MENU_HEIGHT = 160;

function mentionItemLabel(item: MentionItem) {
    return item.label || item.id;
}

type ActivityMentionListItem = MentionItem & { disabled?: boolean };

function isMentionItemDisabled(item: MentionItem): boolean {
    return Boolean((item as ActivityMentionListItem).disabled);
}

function moveMentionSelection(items: MentionItem[], current: number, delta: number): number {
    if (items.length === 0) return 0;
    let next = current;
    for (let step = 0; step < items.length; step += 1) {
        next = Math.min(Math.max(next + delta, 0), items.length - 1);
        if (!isMentionItemDisabled(items[next])) return next;
        if (next === 0 && delta < 0) break;
        if (next === items.length - 1 && delta > 0) break;
    }
    return current;
}

function isComposingKeyboardEvent(event: KeyboardEvent) {
    const maybeNative = (event as KeyboardEvent & { nativeEvent?: KeyboardEvent }).nativeEvent;
    return event.isComposing || Boolean(maybeNative?.isComposing) || event.keyCode === 229;
}

type ActivityMentionSuggestionState = {
    active: boolean;
    query: string;
    range: { from: number; to: number } | null;
};

export type ActivityMentionSuggestionOptions = {
    char: string;
    name: string;
    items: (props: { query: string }) => MentionItem[] | Promise<MentionItem[]>;
    render: () => MentionSuggestionRenderer;
    minQueryLength?: number;
    allowSpaces?: boolean;
    appendText?: string;
    invalidNodes?: string[];
    debounce?: number;
    decorationClass?: string;
    decorationTag?: string;
    shouldShow?: (props: { state: EditorState; view: EditorView }) => boolean;
};

const EMPTY_MENTION_STATE: ActivityMentionSuggestionState = {
    active: false,
    query: '',
    range: null,
};

export const activityMentionSuggestionPluginKey = new PluginKey<ActivityMentionSuggestionState>('activityMentionSuggestion');

function findActivityMentionQuery(
    state: EditorState,
    triggerChar: string,
    allowSpaces: boolean,
    invalidNodes: string[],
): Pick<ActivityMentionSuggestionState, 'query' | 'range'> | null {
    const { selection } = state;
    if (!selection.empty) return null;
    const { $from } = selection;
    if ($from.parent.type.spec.code) return null;
    const activeMarks = state.storedMarks ?? $from.marks();
    if (activeMarks.some((mark) => mark.type.name === 'code')) return null;
    if (invalidNodes.includes($from.parent.type.name)) return null;

    const textBefore = $from.parent.textBetween(0, $from.parentOffset, undefined, '\uFFFC');
    const triggerIndex = textBefore.lastIndexOf(triggerChar);
    if (triggerIndex === -1) return null;

    const query = textBefore.slice(triggerIndex + triggerChar.length);
    const validPattern = allowSpaces ? /^[^\r\n@]*$/ : /^[^\s@]*$/;
    if (!validPattern.test(query)) return null;

    return {
        query,
        range: {
            from: $from.start() + triggerIndex,
            to: $from.pos,
        },
    };
}

export function createActivityMentionSuggestionPlugin(options: ActivityMentionSuggestionOptions, nodeType: NodeType | null) {
    const minQueryLength = options.minQueryLength ?? 0;
    const allowSpaces = options.allowSpaces ?? false;
    const appendText = options.appendText ?? ' ';
    const invalidNodes = options.invalidNodes ?? [];
    const debounceMs = options.debounce ?? 0;
    let debounceTimer: number | undefined;
    const decorationClass = options.decorationClass ?? 'mention-suggestion';
    const decorationTag = options.decorationTag ?? 'span';
    let renderer: MentionSuggestionRenderer | null = null;

    function cleanup() {
        window.clearTimeout(debounceTimer);
        debounceTimer = undefined;
    }

    function notifyRenderer(props: MentionSuggestionProps) {
        if (!renderer) {
            renderer = options.render();
            renderer.onStart(props);
            return;
        }
        renderer.onUpdate(props);
    }

    return new Plugin<ActivityMentionSuggestionState>({
        key: activityMentionSuggestionPluginKey,
        state: {
            init: () => ({ ...EMPTY_MENTION_STATE }),
            apply(transaction, previous, _oldState, newState) {
                if (transaction.getMeta(activityMentionSuggestionPluginKey) === 'dismiss') {
                    return { ...EMPTY_MENTION_STATE };
                }
                if (!transaction.docChanged && !transaction.selectionSet) return previous;
                const result = findActivityMentionQuery(newState, options.char, allowSpaces, invalidNodes);
                if (result && result.query.length >= minQueryLength) {
                    return { active: true, query: result.query, range: result.range };
                }
                return previous.active ? { ...EMPTY_MENTION_STATE } : previous;
            },
        },
        view(editorView: EditorView) {
            const onClickOutside = (event: MouseEvent) => {
                const pluginState = activityMentionSuggestionPluginKey.getState(editorView.state);
                if (!pluginState?.active) return;
                const target = event.target;
                if (!(target instanceof Node)) return;
                if (editorView.dom.contains(target)) return;
                if (document.querySelector('.activity-mention-suggestion')?.contains(target)) return;
                editorView.dispatch(editorView.state.tr.setMeta(activityMentionSuggestionPluginKey, 'dismiss'));
            };
            document.addEventListener('mousedown', onClickOutside, true);
            return {
                update(view) {
                    const pluginState = activityMentionSuggestionPluginKey.getState(view.state);
                    if (pluginState?.active && pluginState.range) {
                        if (options.shouldShow && !options.shouldShow({ state: view.state, view })) {
                            if (renderer) {
                                cleanup();
                                renderer.onExit();
                                renderer = null;
                            }
                            return;
                        }

                        const command = (item: MentionItem) => {
                            const currentState = activityMentionSuggestionPluginKey.getState(view.state);
                            if (!currentState?.range || !nodeType) return;
                            const { tr } = view.state;
                            tr.replaceWith(currentState.range.from, currentState.range.to, nodeType.create({
                                id: item.id,
                                label: item.label,
                                type: options.name,
                            }));
                            if (appendText) tr.insertText(appendText);
                            view.dispatch(tr);
                        };
                        const clientRect = () => {
                            const currentState = activityMentionSuggestionPluginKey.getState(view.state);
                            if (!currentState?.range) return null;
                            try {
                                const coords = view.coordsAtPos(currentState.range.from);
                                return new DOMRect(coords.left, coords.top, 0, coords.bottom - coords.top);
                            } catch {
                                return null;
                            }
                        };
                        const fetchAndRender = () => {
                            const currentState = activityMentionSuggestionPluginKey.getState(view.state);
                            if (!currentState?.active || !currentState.range) return;
                            const result = options.items({ query: currentState.query });
                            if (result instanceof Promise) {
                                void result.then((items) => {
                                    const latestState = activityMentionSuggestionPluginKey.getState(view.state);
                                    if (!latestState?.active || !latestState.range) return;
                                    notifyRenderer({
                                        query: latestState.query,
                                        range: latestState.range,
                                        items,
                                        command,
                                        clientRect,
                                        element: view.dom,
                                    });
                                }).catch(() => undefined);
                                return;
                            }
                            notifyRenderer({
                                query: currentState.query,
                                range: currentState.range,
                                items: result,
                                command,
                                clientRect,
                                element: view.dom,
                            });
                        };

                        cleanup();
                        if (debounceMs > 0) {
                            debounceTimer = window.setTimeout(fetchAndRender, debounceMs);
                        } else {
                            fetchAndRender();
                        }
                    } else if (renderer) {
                        cleanup();
                        renderer.onExit();
                        renderer = null;
                    }
                },
                destroy() {
                    document.removeEventListener('mousedown', onClickOutside, true);
                    cleanup();
                    if (renderer) {
                        renderer.onExit();
                        renderer = null;
                    }
                },
            };
        },
        props: {
            handleDOMEvents: {
                keydown(view, event) {
                    const pluginState = activityMentionSuggestionPluginKey.getState(view.state);
                    if (!pluginState?.active) return false;
                    if (event.key === 'Escape') {
                        event.preventDefault();
                        view.dispatch(view.state.tr.setMeta(activityMentionSuggestionPluginKey, 'dismiss'));
                        return true;
                    }
                    if (!renderer) return false;
                    const handled = renderer.onKeyDown(event);
                    if (handled) event.preventDefault();
                    return handled;
                },
            },
            decorations(state) {
                const pluginState = activityMentionSuggestionPluginKey.getState(state);
                if (!pluginState?.active || !pluginState.range) return DecorationSet.empty;
                return DecorationSet.create(state.doc, [
                    Decoration.inline(pluginState.range.from, pluginState.range.to, {
                        class: decorationClass,
                        nodeName: decorationTag,
                    }),
                ]);
            },
        },
    });
}

export const ActivityMentionSuggestion = Extension.create<ActivityMentionSuggestionOptions>({
    name: 'activityMentionSuggestion',
    addOptions() {
        return {
            char: '@',
            name: 'user',
            items: () => [],
            render: createActivityMentionSuggestionRenderer(),
        };
    },
    addProseMirrorPlugins() {
        const editor = this.editor as { schema?: { nodes?: Record<string, NodeType> } };
        return [createActivityMentionSuggestionPlugin(this.options, editor.schema?.nodes?.mention ?? null)];
    },
});


/** Scrollable @ mention picker. The stock renderer only mounts 8 rows, so extra matches cannot scroll. */
export function createActivityMentionSuggestionRenderer(): () => MentionSuggestionRenderer {
    return () => {
        let container: HTMLDivElement | null = null;
        let currentProps: MentionSuggestionProps | null = null;
        let selectedIndex = 0;
        let cleanupFloating: (() => void) | null = null;
        let cleanupMenuScroll: (() => void) | null = null;

        function render() {
            if (!container || !currentProps) return;
            const { items, command } = currentProps;
            container.replaceChildren();
            if (items.length === 0) {
                const empty = document.createElement('div');
                empty.className = 'dm-mention-suggestion-empty';
                empty.textContent = '未找到匹配用户';
                container.append(empty);
                return;
            }

            items.forEach((item, index) => {
                const disabled = isMentionItemDisabled(item);
                const button = document.createElement('button');
                button.type = 'button';
                button.className = [
                    'dm-mention-suggestion-item',
                    index === selectedIndex ? 'dm-mention-suggestion-item--selected' : '',
                    disabled ? 'dm-mention-suggestion-item--disabled' : '',
                ].filter(Boolean).join(' ');
                button.setAttribute('role', 'option');
                button.setAttribute('aria-selected', String(index === selectedIndex));
                button.setAttribute('aria-disabled', String(disabled));
                if (disabled) {
                    button.disabled = true;
                    button.title = 'Abee 思考中，请稍后再 @Abee';
                }

                const avatarUrl = typeof item.avatarUrl === 'string' ? item.avatarUrl : '';
                if (avatarUrl) {
                    const avatar = document.createElement('img');
                    avatar.className = 'activity-mention-suggestion__avatar';
                    avatar.src = avatarUrl;
                    avatar.alt = '';
                    avatar.width = 20;
                    avatar.height = 20;
                    button.append(avatar);
                }

                const label = document.createElement('span');
                label.className = 'dm-mention-suggestion-label';
                label.textContent = mentionItemLabel(item);
                button.append(label);

                button.addEventListener('mousedown', (event) => {
                    event.preventDefault();
                    event.stopPropagation();
                });
                button.addEventListener('click', () => {
                    if (disabled) return;
                    command(item);
                });
                button.addEventListener('mousemove', () => {
                    if (selectedIndex === index || !container) return;
                    const previous = container.querySelector('.dm-mention-suggestion-item--selected');
                    previous?.classList.remove('dm-mention-suggestion-item--selected');
                    previous?.setAttribute('aria-selected', 'false');
                    selectedIndex = index;
                    button.classList.add('dm-mention-suggestion-item--selected');
                    button.setAttribute('aria-selected', 'true');
                });
                container?.append(button);

                // Abee 置顶时与其它协作者之间加细分隔线
                if (item.id === ABEE_MENTION_USER_ID && index < items.length - 1) {
                    const divider = document.createElement('div');
                    divider.className = 'activity-mention-suggestion__abee-divider';
                    divider.setAttribute('role', 'separator');
                    container?.append(divider);
                }
            });

            const selected = container.querySelector<HTMLElement>('.dm-mention-suggestion-item--selected');
            if (typeof selected?.scrollIntoView === 'function') {
                selected.scrollIntoView({ block: 'nearest' });
            }
        }

        function updatePosition() {
            if (!container || !currentProps?.clientRect) return;
            cleanupFloating?.();
            const virtualEl = {
                getBoundingClientRect: () => currentProps?.clientRect?.() ?? new DOMRect(0, 0, 0, 0),
            };
            cleanupFloating = positionFloating(virtualEl, container, {
                placement: 'top-start',
                offsetValue: 4,
                constrainHeight: { minHeight: MIN_MENU_HEIGHT },
            });
        }

        function resolveInitialSelectedIndex(items: MentionItem[]) {
            const firstEnabled = items.findIndex((item) => !isMentionItemDisabled(item));
            return firstEnabled >= 0 ? firstEnabled : 0;
        }

        return {
            onStart(props) {
                currentProps = props;
                selectedIndex = resolveInitialSelectedIndex(props.items);
                container = document.createElement('div');
                container.className = 'dm-mention-suggestion activity-mention-suggestion';
                container.setAttribute('role', 'listbox');
                container.setAttribute('aria-label', '提及协作者');
                const drawerContent = props.element.closest('[data-right-drawer-content]');
                (drawerContent ?? document.body).append(container);
                cleanupMenuScroll = bindActivityFloatingMenuScroll(container);
                render();
                updatePosition();
            },
            onUpdate(props) {
                currentProps = props;
                selectedIndex = resolveInitialSelectedIndex(props.items);
                render();
                updatePosition();
            },
            onExit() {
                cleanupFloating?.();
                cleanupFloating = null;
                cleanupMenuScroll?.();
                cleanupMenuScroll = null;
                container?.remove();
                container = null;
                currentProps = null;
                selectedIndex = 0;
            },
            onKeyDown(event) {
                if (!currentProps) return false;
                if (isComposingKeyboardEvent(event)) return false;
                const maxIndex = currentProps.items.length - 1;
                if (maxIndex < 0) return false;
                if (event.key === 'ArrowDown') {
                    selectedIndex = moveMentionSelection(currentProps.items, selectedIndex, 1);
                    render();
                    return true;
                }
                if (event.key === 'ArrowUp') {
                    selectedIndex = moveMentionSelection(currentProps.items, selectedIndex, -1);
                    render();
                    return true;
                }
                if (event.key === 'Enter') {
                    const item = currentProps.items[selectedIndex];
                    if (item && !isMentionItemDisabled(item)) currentProps.command(item);
                    return true;
                }
                return false;
            },
        };
    };
}
