import { useEffect, useId, useRef, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconCircleCheck, IconLoader2, IconPencil } from '@/ui/icons';
import './DetailHeaderTitle.css';

/** Shared borderless title editor: Enter/blur saves, Escape discards the draft. */
export function DetailHeaderTitle({ title, readOnly = false, label = '标题', onSave, onEditStart, editing: controlledEditing, onEditingChange, onDirtyChange, maxLength, allowEmpty = false, placeholder, className = '' }: {
    onDirtyChange?: (dirty: boolean) => void;
    allowEmpty?: boolean; placeholder?: string; className?: string;
    title: string; readOnly?: boolean; label?: string; maxLength?: number; onSave: (title: string) => Promise<unknown>;
    onEditStart?: () => void; editing?: boolean; onEditingChange?: (editing: boolean) => void;
}) {
    const trigger = useRef<HTMLButtonElement>(null);
    const text = useRef<HTMLSpanElement>(null);
    const input = useRef<HTMLInputElement>(null);
    const busy = useRef(false);
    const submitted = useRef<string>();
    const activeEdit = useRef(false);
    const composing = useRef(false);
    const pendingBlur = useRef(false);
    const mounted = useRef(true);
    const successTimer = useRef<ReturnType<typeof setTimeout>>();
    const errorId = useId();
    const titleId = useId();
    const [localEditing, setLocalEditing] = useState(false);
    const editing = controlledEditing ?? localEditing;
    const setEditing = (next: boolean) => { setLocalEditing(next); onEditingChange?.(next); };
    const [draft, setDraft] = useState(title);
    const [saving, setSaving] = useState(false);
    const [saved, setSaved] = useState(false);
    const [error, setError] = useState('');
    const [overflow, setOverflow] = useState(false);
    const [width, setWidth] = useState(240);
    useEffect(() => {
        if (editing || !text.current) return;
        const element = text.current;
        const measure = () => setOverflow(element.scrollWidth > element.clientWidth);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        return () => observer.disconnect();
    }, [editing, title]);
    useEffect(() => {
        mounted.current = true;
        return () => { mounted.current = false; clearTimeout(successTimer.current); };
    }, []);
    useEffect(() => {
        activeEdit.current = editing;
        if (editing) { input.current?.focus(); input.current?.select(); }
    }, [editing]);
    useEffect(() => { if (readOnly && !busy.current) { activeEdit.current = false; setEditing(false); } }, [readOnly]);
    const close = (restoreFocus = true) => {
        activeEdit.current = false;
        pendingBlur.current = false;
        setEditing(false); onDirtyChange?.(false); setError('');
        if (restoreFocus) requestAnimationFrame(() => {
            if (mounted.current && document.activeElement === document.body) trigger.current?.focus();
        });
    };
    const save = async (restoreFocus: boolean, value = draft) => {
        if (busy.current || readOnly || !activeEdit.current) return;
        const next = value.trim();
        if (!next && !allowEmpty) { setError(`请输入${label}`); return; }
        if (maxLength && next.length > maxLength) { setError(`${label}最多 ${maxLength} 字`); return; }
        if (next === title) { close(restoreFocus); return; }
        clearTimeout(successTimer.current);
        submitted.current = next;
        busy.current = true; setSaving(true); setSaved(false); setError('');
        try {
            await onSave(next);
            if (!mounted.current) return;
            // A user may have moved on while the request was pending. Never steal that focus.
            close(restoreFocus && document.activeElement === input.current);
            setSaved(true);
            successTimer.current = setTimeout(() => setSaved(false), 2000);
        } catch {
            if (mounted.current) setError('保存失败，请按 Enter 重试');
        } finally {
            busy.current = false;
            if (mounted.current) setSaving(false);
        }
    };
    // A parent may retry the exact failed request from its page-level error panel.
    useEffect(() => {
        if (error && !saving && submitted.current === title && draft.trim() === title) close(false);
    }, [title, error, saving]);
    const feedback = (saving || saved) && <span className={`detail-heading-feedback${saving ? ' is-saving' : ' is-saved'}`}
        role="status" aria-live="polite" aria-label={saving ? `正在保存${label}` : `${label}已保存`}>
        {saving ? <IconLoader2 size={14} aria-hidden /> : <IconCircleCheck size={14} aria-hidden />}
    </span>;
    if (editing) return <div className={`detail-heading-edit ${className}`} style={{ width }} aria-busy={saving}
        onKeyDown={event => {
            if (composing.current || event.nativeEvent.isComposing || event.keyCode === 229) return;
            if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); if (!busy.current) close(); }
        }}>
        {feedback}
        <input ref={input} aria-label={label} placeholder={placeholder} value={draft} maxLength={maxLength} readOnly={saving}
            aria-invalid={Boolean(error)} aria-describedby={error ? errorId : undefined}
            onChange={event => { setDraft(event.target.value); onDirtyChange?.(event.target.value.trim() !== title); setError(''); }}
            onCompositionStart={() => { composing.current = true; }}
            onCompositionEnd={event => {
                composing.current = false;
                if (pendingBlur.current) { pendingBlur.current = false; void save(false, event.currentTarget.value); }
            }}
            onBlur={event => {
                if (composing.current) { pendingBlur.current = true; return; }
                void save(false, event.currentTarget.value);
            }}
            onKeyDown={event => {
                if (event.key === 'Enter' && !composing.current && !event.nativeEvent.isComposing && event.keyCode !== 229) {
                    event.preventDefault(); event.stopPropagation(); void save(true);
                }
            }} />
        {error && <span id={errorId} className="detail-heading-message" role="alert">{error}</span>}
    </div>;
    return <Tooltip label={title} disabled={!overflow} position="bottom-start" events={{ hover: true, focus: true, touch: false }}>
        <button ref={trigger} type="button" className={`detail-heading ${className}`} aria-label={readOnly ? title : `编辑${label}`}
            aria-disabled={readOnly} aria-describedby={titleId} onClick={() => {
                if (readOnly || busy.current) return;
                setWidth(Math.max(240, trigger.current?.getBoundingClientRect().width ?? 0));
                onEditStart?.(); clearTimeout(successTimer.current); setSaved(false);
                composing.current = false; pendingBlur.current = false; activeEdit.current = true;
                setDraft(title); setError(''); setEditing(true);
            }}>
            {feedback}
            <span className="detail-heading-text" ref={text} id={titleId}>{title || placeholder}</span>
            {!readOnly && <IconPencil size={12} aria-hidden className="detail-heading-hint" />}
        </button>
    </Tooltip>;
}
