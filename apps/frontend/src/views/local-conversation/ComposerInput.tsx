import { useLayoutEffect, useRef, useState } from 'react';
import { EditorState, TextSelection } from '@domternal/pm/state';
import { EditorView } from '@domternal/pm/view';
import { history, undo, redo } from '@domternal/pm/history';
import { keymap } from '@domternal/pm/keymap';
import { createComposerDocument, readComposerDocument, composerSchema } from './composerDocument';
import { RequestContextPicker, type HubItem, type RequestContextChoice } from './RequestContextPicker';

export function contextTrigger(text: string, caret: number) {
    if (caret < 0) return undefined;
    const match = /(?:^|\s)([@/])([^\s@/]*?)$/.exec(text.slice(0, caret));
    if (!match) return undefined;
    return { kind: match[1] === '@' ? 'agent' as const : 'skill' as const, query: match[2], start: caret - match[2].length - 1, end: caret };
}

type Props = {
    scope?: string; workflowStepID?: string; workItemID?: string; value: string; onChange: (value: string) => void;
    context: RequestContextChoice; onContextChange: (value: RequestContextChoice) => void;
    'aria-label'?: string; placeholder?: string; disabled?: boolean;
    /** Share Hub triggers and keyboard search across execution surfaces. */
    resourceShortcuts?: boolean;
    onKeyDown?: (event: KeyboardEvent) => void;
    onPaste?: (event: ClipboardEvent) => void;
};
export function ComposerInput(props: Props) {
    const { scope, workItemID, value, context, disabled } = props;
    const editorScope = useRef(scope);
    const host = useRef<HTMLDivElement>(null);
    const editor = useRef<EditorView>();
    const latest = useRef(props); latest.current = props;
    const keyboard = useRef<((event: KeyboardEvent) => boolean) | undefined>();
    const [revision, refresh] = useState(0);
    const [focused, setFocused] = useState(false);
    const [composing, setComposing] = useState(false);
    const [dismissed, setDismissed] = useState(false);
    useLayoutEffect(() => {
        const view = new EditorView(host.current!, {
            state: EditorState.create({ schema: composerSchema, doc: createComposerDocument(latest.current.value, latest.current.context.skills), plugins: [history(), keymap({ 'Mod-z': undo, 'Mod-Shift-z': redo, 'Mod-y': redo, 'Mod-a': (state, dispatch) => { dispatch?.(state.tr.setSelection(TextSelection.create(state.doc, 0, state.doc.content.size))); return true; } })] }),
            editable: () => !latest.current.disabled,
            attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': latest.current['aria-label'] || '消息', class: 'cli-composer-editor' },
            dispatchTransaction(transaction) {
                view.updateState(view.state.apply(transaction));
                if (transaction.docChanged) {
                    const next = readComposerDocument(view.state.doc);
                    const current = latest.current;
                    current.onChange(next.text);
                    if (JSON.stringify(next.skills) !== JSON.stringify(current.context.skills)) current.onContextChange({ ...current.context, skills: next.skills });
                    setDismissed(false);
                }
                refresh((n) => n + 1);
            },
            handleKeyDown(view, event) {
                if (latest.current.disabled) return true;
                if (view.composing || event.isComposing || event.keyCode === 229) return false;
                if (keyboard.current?.(event)) { event.stopPropagation(); return true; }
                latest.current.onKeyDown?.(event);
                if (event.defaultPrevented) return true;
                const { from, to, empty } = view.state.selection;
                if (event.key === 'Enter' && !event.repeat) { view.dispatch(view.state.tr.insertText('\n')); return true; }
                if (event.key === 'Backspace' || event.key === 'Delete') {
                    const adjacent = event.key === 'Backspace' ? view.state.doc.resolve(from).nodeBefore : view.state.doc.resolve(to).nodeAfter;
                    if (!empty || adjacent?.type.name === 'skill') {
                        view.dispatch(view.state.tr.delete(empty && event.key === 'Backspace' ? from - 1 : from, empty && event.key === 'Delete' ? to + 1 : to));
                        return true;
                    }
                }
                return false;
            },
            handlePaste(view, event) {
                if (latest.current.disabled) return true;
                latest.current.onPaste?.(event);
                const text = event.clipboardData?.getData('text/plain');
                if (text) view.dispatch(view.state.tr.insertText(text));
                return true;
            },
            handleDrop: () => true,
            clipboardTextSerializer: (slice) => slice.content.textBetween(0, slice.content.size, '\n', (node) => node.type.name === 'skill' ? node.attrs.item.displayName || node.attrs.item.name : ''),
            handleDOMEvents: {
                focus: () => { setFocused(true); return false; },
                blur: () => { setFocused(false); return false; },
                compositionstart: () => { setComposing(true); return false; },
                compositionend: () => { setComposing(false); return false; },
            },
        });
        editor.current = view; setDismissed(true); refresh((n) => n + 1);
        return () => { editor.current = undefined; view.destroy(); };
    }, []);
    useLayoutEffect(() => {
        const view = editor.current;
        if (!view) return;
        if (editorScope.current !== scope) {
            editorScope.current = scope;
            view.updateState(EditorState.create({ schema: composerSchema, doc: createComposerDocument(value, context.skills), plugins: view.state.plugins }));
            setDismissed(true); refresh((n) => n + 1);
        }
        // Update the placeholder even while IME owns the document DOM.
        view.setProps({ editable: () => !disabled, attributes: (state) => ({ role: 'textbox', 'aria-multiline': 'true', 'aria-label': props['aria-label'] || '消息', 'aria-disabled': String(!!disabled), 'data-placeholder': props.placeholder || '', 'data-empty': String(!composing && !view.composing && state.doc.content.size === 0), class: 'cli-composer-editor' }) });
        if (view.composing) return;
        const current = readComposerDocument(view.state.doc);
        if (current.text !== value || JSON.stringify(current.skills) !== JSON.stringify(context.skills)) {
            const offset = readComposerDocument(view.state.doc.cut(0, view.state.selection.from)).text.length;
            const doc = createComposerDocument(value, context.skills, Math.min(offset, value.length));
            if (!doc.eq(view.state.doc)) {
                const cursor = Math.min(view.state.selection.from, doc.content.size);
                const tr = view.state.tr.replaceWith(0, view.state.doc.content.size, doc.content).setMeta('addToHistory', false);
                tr.setSelection(TextSelection.create(tr.doc, cursor));
                view.updateState(view.state.apply(tr)); refresh((n) => n + 1);
            }
        }
        const normalized = readComposerDocument(view.state.doc).skills;
        if (JSON.stringify(normalized) !== JSON.stringify(context.skills)) props.onContextChange({ ...props.context, skills: normalized });
    }, [scope, value, context.skills, disabled, props.placeholder, props['aria-label'], composing, revision]);
    const view = editor.current;
    const trigger = props.resourceShortcuts !== false && view && focused && !disabled && !composing && !dismissed && view.state.selection.empty
        ? contextTrigger(view.state.doc.textBetween(0, view.state.doc.content.size, '', '\ufffc'), view.state.selection.from) : undefined;
    const shortcut = trigger && view ? {
        key: JSON.stringify([scope, value, context.skills, trigger.start, trigger.end]), kind: trigger.kind, query: trigger.query,
        onClose: () => setDismissed(true),
        onDone: (skill?: HubItem) => {
            const current = editor.current;
            if (!current) return;
            let tr = current.state.tr.delete(trigger.start, trigger.end);
            let position = trigger.start;
            if (skill) {
                const duplicates: number[] = [];
                tr.doc.forEach((node, offset) => { if (node.type.name === 'skill' && node.attrs.item.id === skill.id) duplicates.push(offset); });
                for (const offset of duplicates.reverse()) { tr.delete(offset, offset + 1); if (offset < position) position--; }
                tr.insert(position, [composerSchema.nodes.skill.create({ item: skill }), composerSchema.text(' ')]);
                position += 2;
            }
            tr.setSelection(TextSelection.create(tr.doc, position));
            current.dispatch(tr); setDismissed(true); current.focus();
        },
    } : undefined;
    return <div className="cli-composer-input">
        {shortcut && <RequestContextPicker key={scope} workflowStepID={props.workflowStepID} workItemID={workItemID} shortcut={shortcut} keyboard={keyboard} value={context} disabled={!!disabled} onChange={props.onContextChange} />}
        <div ref={host} />
    </div>;
}
