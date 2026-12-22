import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { Textarea } from '@gate/gate-ui';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertySelectionFooter } from '@/ui/PropertySelectionFooter';
import { IconChevronDown } from '@/ui/icons';
import { SidebarFieldTrigger } from './requirementDetailSidebarRowLayout';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import './sidebarMultilineTextField.css';

/** Shared multiline property; explicit save by default, with opt-in legacy blur saving. */
export function SidebarMultilineTextField({ label, value, resetKey, readOnly = false, saving = false, placeholder, hint, onSave, saveOnDismiss = false }: {
    /** Legacy project text fields save on outside blur; requirement fields remain explicit-save. */
    saveOnDismiss?: boolean;
    label: string;
    value: string;
    resetKey: string;
    readOnly?: boolean;
    saving?: boolean;
    placeholder?: string;
    hint?: string;
    onSave: (value: string) => Promise<unknown> | unknown;
}) {
    const [opened, setOpened] = useState(false);
    const [draft, setDraft] = useState(value);
    const [error, setError] = useState('');
    const [localSaving, setLocalSaving] = useState(false);
    const [expanded, setExpanded] = useState(false);
    const [long, setLong] = useState(false);
    const busy = saving || localSaving;
    const pending = useRef(false);
    const generation = useRef(0);
    const composing = useRef(false);
    const restoreFocus = useRef(true);
    const trigger = useRef<HTMLButtonElement>(null);
    const input = useRef<HTMLTextAreaElement>(null);
    const preview = useRef<HTMLSpanElement>(null);
    const contentId = useId();
    const hintId = useId();
    const feedbackId = useId();

    const cancel = () => {
        if (pending.current || saving) return;
        setOpened(false);
        setDraft(value);
        setError('');
    };
    useRequirementDetailEditReset(() => { restoreFocus.current = false; cancel(); });
    useEffect(() => {
        generation.current += 1;
        pending.current = false;
        setLocalSaving(false);
        setOpened(false); setDraft(value); setError(''); setExpanded(false);
        return () => { generation.current += 1; };
    }, [resetKey]);
    useEffect(() => { if (readOnly) setOpened(false); }, [readOnly]);
    useLayoutEffect(() => {
        const element = preview.current;
        const measure = () => setLong(Boolean(element && element.scrollHeight > 40));
        measure();
        if (!element) return;
        const observer = new ResizeObserver(measure);
        observer.observe(element);
        return () => observer.disconnect();
    }, [value, expanded]);

    const save = async () => {
        if (readOnly || pending.current || saving || composing.current) return;
        const next = draft.trim();
        if (next === value.trim()) { cancel(); return; }
        pending.current = true; setLocalSaving(true); setError('');
        const requestGeneration = generation.current;
        try {
            await onSave(next);
            if (generation.current !== requestGeneration) return;
            setOpened(false);
            setExpanded(false);
        } catch {
            if (generation.current !== requestGeneration) return;
            setError('保存失败，内容已保留，请重试');
        } finally {
            if (generation.current === requestGeneration) {
                pending.current = false; setLocalSaving(false);
            }
        }
    };

    return <Popover.Root open={opened} onOpenChange={next => { if (!next) cancel(); }}>
        <Popover.Anchor asChild>
            <div className="sidebar-multiline-property">
                <SidebarFieldTrigger buttonRef={trigger} label={label} readOnly={readOnly || saving}
                    className="sidebar-multiline-trigger" innerClassName="sidebar-multiline-value"
                    onClick={() => {
                        notifyRequirementDetailEditStart();
                        restoreFocus.current = true;
                        composing.current = false;
                        setDraft(value); setError(''); setOpened(true);
                    }}>
                    {value.trim() ? <span ref={preview} id={contentId} className={`sidebar-multiline-preview ${expanded ? '' : 'line-clamp-2'}`}>{value.trim()}</span> : <PropertyEmptyValue field={label} action="填写" readOnly={readOnly} />}
                </SidebarFieldTrigger>
                {long && <div className="sidebar-multiline-expand">
                    <button type="button" aria-controls={contentId} aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
                        {expanded ? '收起' : '展开'}<IconChevronDown size={12} stroke={1.5} aria-hidden style={{ transform: expanded ? 'rotate(180deg)' : undefined }} />
                    </button>
                </div>}
            </div>
        </Popover.Anchor>
        <Popover.Portal>
            <Popover.Content className="sidebar-text-editor" align="end" side="bottom" sideOffset={6} collisionPadding={12}
                aria-label={`编辑${label}`} aria-busy={busy}
                onOpenAutoFocus={event => { event.preventDefault(); input.current?.focus(); }}
                onCloseAutoFocus={event => { event.preventDefault(); if (restoreFocus.current) trigger.current?.focus(); }}
                onInteractOutside={event => {
                    if (pending.current || saving) { event.preventDefault(); return; }
                    restoreFocus.current = false;
                    if (saveOnDismiss) { event.preventDefault(); void save(); }
                }}
                onEscapeKeyDown={event => {
                    event.stopPropagation();
                    if (pending.current || saving || composing.current || event.isComposing) event.preventDefault();
                    else restoreFocus.current = true;
                }}>
                <div className="px-3 pt-3">
                    <Textarea ref={input} aria-label={label} value={draft} readOnly={busy}
                        aria-invalid={Boolean(error)} aria-describedby={`${hintId} ${feedbackId}`}
                        placeholder={placeholder} autosize minRows={3} maxRows={8} resize="none"
                        onCompositionStart={() => { composing.current = true; }}
                        onCompositionEnd={() => { composing.current = false; }}
                        onChange={event => { setDraft(event.currentTarget.value); setError(''); }}
                        classNames={{ input: '!text-[13px] !font-normal !leading-5', container: '!rounded-[6px]' }} />
                    <p id={hintId} className="mb-0 mt-2 text-[11px] leading-4 text-[var(--color-text-text-secondary)]">{hint}</p>
                </div>
                <div id={feedbackId}><PropertySelectionFooter saving={busy} error={error} onCancel={() => { restoreFocus.current = true; cancel(); }} onSave={() => void save()} /></div>
            </Popover.Content>
        </Popover.Portal>
    </Popover.Root>;
}
