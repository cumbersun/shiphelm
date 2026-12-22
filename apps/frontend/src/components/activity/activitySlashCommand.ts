import {
    Extension,
    FloatingMenuController,
    type Editor,
    type FloatingMenuItem,
    type FloatingMenuItemsOverride,
} from '@domternal/core';
import { Plugin, PluginKey, type EditorState, type Transaction } from '@domternal/pm/state';
import { Decoration, DecorationSet, type EditorView } from '@domternal/pm/view';
import { ReplaceStep } from '@domternal/pm/transform';
import {
    filterSlashItems,
    type SlashCommandProps,
    type SlashCommandRenderer,
} from '@domternal/extension-block-controls';
import { createActivitySlashRenderer } from './activitySlashMenu';

export const ACTIVITY_SLASH_PLUGIN_KEY = new PluginKey<ActivitySlashPluginState>('activitySlashCommand');
const PM_LEAF_PLACEHOLDER = '\uFFFC';

type ActivitySlashPluginState = {
    active: boolean;
    query: string;
    range: { from: number; to: number } | null;
};

const ACTIVITY_SLASH_INITIAL_STATE: ActivitySlashPluginState = {
    active: false,
    query: '',
    range: null,
};

function justTypedSlash(tr: Transaction, char: string) {
    if (tr.steps.length !== 1) return false;
    const step = tr.steps[0];
    if (!(step instanceof ReplaceStep)) return false;
    const slice = step.slice;
    if (slice.size !== 1 || slice.openStart !== 0 || slice.openEnd !== 0) return false;
    const node = slice.content.firstChild;
    return Boolean(node && node.isText && node.text === char);
}

function findSlashQuery(state: EditorState, char: string, invalidNodes: string[]) {
    const { selection } = state;
    if (!selection.empty) return null;
    const { $from } = selection;
    if ($from.parent.type.spec.code) return null;
    if (invalidNodes.includes($from.parent.type.name)) return null;
    const textBefore = $from.parent.textBetween(
        0,
        $from.parentOffset,
        undefined,
        PM_LEAF_PLACEHOLDER,
    );
    const triggerIndex = textBefore.lastIndexOf(char);
    if (triggerIndex === -1) return null;
    const queryText = textBefore.slice(triggerIndex + char.length);
    if (/[\n\t]/.test(queryText)) return null;
    const from = $from.start() + triggerIndex;
    const to = $from.pos;
    return { query: queryText, range: { from, to } };
}

function filterByCursorAncestors(items: FloatingMenuItem[], editor: Editor) {
    const { $from } = editor.view.state.selection;
    let wrappingListType: string | null = null;
    for (let depth = $from.depth; depth >= 1; depth -= 1) {
        const typeName = $from.node(depth).type.name;
        if (typeName === 'listItem' || typeName === 'taskItem') {
            if ($from.index(depth) === 0 && depth >= 1) {
                wrappingListType = $from.node(depth - 1).type.name;
            }
            break;
        }
    }
    return items.filter((item) => {
        if (!item.hideWhenInside || item.hideWhenInside.length === 0) return true;
        if (!wrappingListType) return true;
        return !item.hideWhenInside.includes(wrappingListType);
    });
}

type ActivitySlashCommandPluginOptions = {
    editor: Editor;
    char: string;
    items?: FloatingMenuItemsOverride;
    render: () => SlashCommandRenderer;
    invalidNodes: string[];
};

function createActivitySlashCommandPlugin(options: ActivitySlashCommandPluginOptions) {
    const { editor, char, items: itemsOverride, render, invalidNodes } = options;
    let renderer: SlashCommandRenderer | null = null;

    return new Plugin<ActivitySlashPluginState>({
        key: ACTIVITY_SLASH_PLUGIN_KEY,
        state: {
            init: () => ({ ...ACTIVITY_SLASH_INITIAL_STATE }),
            apply(tr, prev, _oldState, newState) {
                if (tr.getMeta(ACTIVITY_SLASH_PLUGIN_KEY) === 'dismiss') {
                    return { ...ACTIVITY_SLASH_INITIAL_STATE };
                }
                if (!tr.docChanged && !tr.selectionSet) return prev;
                if (prev.active && prev.range) {
                    let { from, to } = prev.range;
                    if (tr.docChanged) {
                        const fromResult = tr.mapping.mapResult(from);
                        const toResult = tr.mapping.mapResult(to);
                        if (fromResult.deleted) return { ...ACTIVITY_SLASH_INITIAL_STATE };
                        from = fromResult.pos;
                        to = toResult.pos;
                        if (newState.doc.textBetween(from, from + 1, undefined, PM_LEAF_PLACEHOLDER) !== char) {
                            return { ...ACTIVITY_SLASH_INITIAL_STATE };
                        }
                    }
                    if (!newState.selection.empty) return { ...ACTIVITY_SLASH_INITIAL_STATE };
                    const cursor = newState.selection.from;
                    if (cursor < from + 1) return { ...ACTIVITY_SLASH_INITIAL_STATE };
                    if (cursor > to) {
                        if (!tr.docChanged) return { ...ACTIVITY_SLASH_INITIAL_STATE };
                        to = cursor;
                    }
                    const $cursor = newState.doc.resolve(cursor);
                    if ($cursor.parent.type.spec.code) return { ...ACTIVITY_SLASH_INITIAL_STATE };
                    if (invalidNodes.includes($cursor.parent.type.name)) {
                        return { ...ACTIVITY_SLASH_INITIAL_STATE };
                    }
                    const query = newState.doc.textBetween(
                        from + 1,
                        to,
                        undefined,
                        PM_LEAF_PLACEHOLDER,
                    );
                    if (/[\n\t]/.test(query)) return { ...ACTIVITY_SLASH_INITIAL_STATE };
                    return { active: true, query, range: { from, to } };
                }
                if (!tr.docChanged) return prev;
                if (!justTypedSlash(tr, char)) return prev;
                const result = findSlashQuery(newState, char, invalidNodes);
                if (result) return { active: true, query: result.query, range: result.range };
                return prev;
            },
        },
        view(editorView) {
            const editorEl = editorView.dom.closest('.dm-editor');
            let suppressDismissHandler = false;
            const dismissHandler = () => {
                if (suppressDismissHandler) return;
                const state = ACTIVITY_SLASH_PLUGIN_KEY.getState(editor.view.state);
                if (state?.active) {
                    editorView.dispatch(editorView.state.tr.setMeta(ACTIVITY_SLASH_PLUGIN_KEY, 'dismiss'));
                }
            };
            editorEl?.addEventListener('dm:dismiss-overlays', dismissHandler);
            const onClickOutside = (event: MouseEvent) => {
                const state = ACTIVITY_SLASH_PLUGIN_KEY.getState(editorView.state);
                if (!state?.active) return;
                const target = event.target;
                if (!(target instanceof Node)) return;
                if (editorView.dom.contains(target)) return;
                if (document.querySelector('.activity-slash-menu')?.contains(target)) return;
                editorView.dispatch(editorView.state.tr.setMeta(ACTIVITY_SLASH_PLUGIN_KEY, 'dismiss'));
            };
            document.addEventListener('mousedown', onClickOutside, true);
            let wasActive = false;

            return {
                update(view: EditorView) {
                    const state = ACTIVITY_SLASH_PLUGIN_KEY.getState(view.state);
                    if (!state) return;
                    const becameActive = state.active && !wasActive;
                    wasActive = state.active;
                    if (becameActive) {
                        suppressDismissHandler = true;
                        try {
                            editorEl?.dispatchEvent(new Event('dm:dismiss-overlays', { bubbles: false }));
                        } finally {
                            suppressDismissHandler = false;
                        }
                    }
                    if (state.active && state.range) {
                        const items = filterByCursorAncestors(
                            filterSlashItems(FloatingMenuController.resolveItems(editor, itemsOverride), state.query),
                            editor,
                        );
                        const command = (item: FloatingMenuItem) => {
                            const current = ACTIVITY_SLASH_PLUGIN_KEY.getState(view.state);
                            if (!current?.range) return;
                            const tr = view.state.tr;
                            tr.delete(current.range.from, current.range.to);
                            tr.setMeta(ACTIVITY_SLASH_PLUGIN_KEY, 'dismiss');
                            view.dispatch(tr);
                            FloatingMenuController.executeItem(editor, item);
                        };
                        const clientRect = () => {
                            const current = ACTIVITY_SLASH_PLUGIN_KEY.getState(view.state);
                            if (!current?.range) return null;
                            try {
                                const coords = view.coordsAtPos(current.range.from);
                                return new DOMRect(coords.left, coords.top, 0, coords.bottom - coords.top);
                            } catch {
                                return null;
                            }
                        };
                        const props: SlashCommandProps = {
                            editor,
                            query: state.query,
                            range: state.range,
                            items,
                            command,
                            clientRect,
                            element: view.dom,
                        };
                        if (!renderer) {
                            renderer = render();
                            renderer.onStart(props);
                        } else {
                            renderer.onUpdate(props);
                        }
                    } else if (renderer) {
                        renderer.onExit();
                        renderer = null;
                    }
                },
                destroy() {
                    editorEl?.removeEventListener('dm:dismiss-overlays', dismissHandler);
                    document.removeEventListener('mousedown', onClickOutside, true);
                    if (renderer) {
                        try {
                            renderer.onExit();
                        } finally {
                            renderer = null;
                        }
                    }
                },
            };
        },
        props: {
            handleDOMEvents: {
                keydown(view: EditorView, event: KeyboardEvent) {
                    const state = ACTIVITY_SLASH_PLUGIN_KEY.getState(view.state);
                    if (!state?.active) return false;
                    if (event.key === 'Escape') {
                        event.preventDefault();
                        view.dispatch(view.state.tr.setMeta(ACTIVITY_SLASH_PLUGIN_KEY, 'dismiss'));
                        return true;
                    }
                    if (renderer) {
                        const handled = renderer.onKeyDown(event);
                        if (handled) event.preventDefault();
                        return handled;
                    }
                    return false;
                },
            },
            decorations(state: EditorState) {
                const pluginState = ACTIVITY_SLASH_PLUGIN_KEY.getState(state);
                if (!pluginState?.active || !pluginState.range) return DecorationSet.empty;
                return DecorationSet.create(state.doc, [
                    Decoration.inline(pluginState.range.from, pluginState.range.to, {
                        class: 'dm-slash-command-query',
                        nodeName: 'span',
                    }),
                ]);
            },
        },
    });
}

export type ActivitySlashCommandOptions = {
    /** The trigger character. @default '/' */
    char?: string;
    /** Items override: array replaces defaults; function transforms them. */
    items?: FloatingMenuItemsOverride;
    /** Factory returning the popup render callbacks. */
    render?: () => SlashCommandRenderer;
    /** Node types where slash should NOT activate. @default ['codeBlock'] */
    invalidNodes?: string[];
};

/**
 * Notion-style slash command with a relaxed trigger: the menu also opens when
 * `/` is typed right after inline text (not only at a block start / after
 * whitespace). Mirrors `SlashCommand` from `@domternal/extension-block-controls`.
 */
export const ActivitySlashCommand = Extension.create<ActivitySlashCommandOptions>({
    name: 'activitySlashCommand',
    addOptions() {
        return {
            char: '/',
            invalidNodes: ['codeBlock'],
        };
    },
    addProseMirrorPlugins() {
        const editor = this.editor as Editor | null;
        if (!editor) return [];
        return [
            createActivitySlashCommandPlugin({
                editor,
                char: this.options.char ?? '/',
                ...(this.options.items !== undefined && { items: this.options.items }),
                render: this.options.render ?? createActivitySlashRenderer(),
                invalidNodes: this.options.invalidNodes ?? ['codeBlock'],
            }),
        ];
    },
});
