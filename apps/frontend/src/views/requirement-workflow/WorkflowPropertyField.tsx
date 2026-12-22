import './formValidation.css';
import { isInsideRichTextOverlay } from '@/components/richTextHtml';
import { InlineLoading } from '@/ui/InlineLoading';
import { descriptionHtml } from './descriptionHtml';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { SidebarFieldEditor, SidebarFieldTrigger, sidebarFieldValueTextClass } from '../requirement-lifecycle/requirementDetailSidebarRowLayout';
import { Button } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { Check, X } from 'lucide-react';
import { SidebarPropertySelect } from '../requirement-lifecycle/SidebarPropertySelect';
import type { FormValue, RuntimeField } from './runtimeApi';

export function propertyValueText(field: RuntimeField, value: FormValue | undefined) {
    if (value == null || value === '' || (Array.isArray(value) && !value.length)) return '';
    if (field.formType === 'BOOLEAN') return value === true ? '是' : '否';
    if (field.fieldKey === 'description' || field.formType === 'RICH_TEXT') {
        const content = document.createElement('template');
        content.innerHTML = String(value);
        content.content.querySelectorAll('p, div, li, h1, h2, h3, br').forEach(block => block.append(' '));
        return content.content.textContent?.replace(/\s+/g, ' ').trim() || '富文本内容';
    }
    return (Array.isArray(value) ? value : [value]).map(item =>
        field.options?.find(option => option.value === String(item))?.displayName || String(item),
    ).join('、');
}

/** Reuse detail sidebar display/edit rows and the same searchable property selector. */
export function WorkflowPropertyField({ validationError, autoSave = false, draftOnly = false, field, value, disabled, readOnly, onRestore, onSave, prepareSave, children, suggestion, onEditingChange }: {
    validationError?: string; autoSave?: boolean; draftOnly?: boolean; field: RuntimeField; value: FormValue | undefined; disabled: boolean; readOnly: boolean;
    onEditingChange?: (editing: boolean) => void;
    prepareSave?: () => Promise<FormValue | undefined>;
    onRestore: (value: FormValue | undefined) => void; onSave: (next?: FormValue) => Promise<void>;
    children: ReactNode | ((onBlur: () => void) => ReactNode); suggestion?: ReactNode;
}) {
    const [editing, updateEditing] = useState(false);
    const setEditing = (next: boolean) => { onEditingChange?.(next); updateEditing(next); };
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(false);
    const initialValue = useRef(value);
    const savingRef = useRef(false);
    const cancelledRef = useRef(false);
    const editor = useRef<HTMLDivElement>(null);
    const active = editing && !readOnly;
    const expanded = field.fieldKey === 'description' || ['RICH_TEXT', 'TEXTAREA'].includes(field.formType);
    const label = <span title={field.label}>{field.required && <span className="wf-property-required">*</span>}{field.label}</span>;
    useEffect(() => {
        if (active) editor.current?.querySelector<HTMLElement>('input, textarea, [contenteditable=true]')?.focus();
    }, [active]);
    const cancel = () => {
        if (savingRef.current) return;
        cancelledRef.current = true;
        onRestore(initialValue.current); setEditing(false); setError(false);
    };
    const commit = async () => {
        if (disabled || savingRef.current || cancelledRef.current) return;
        if (JSON.stringify(value) === JSON.stringify(initialValue.current)) { setEditing(false); return; }
        savingRef.current = true; setSaving(true); setError(false);
        try {
            const prepared = await prepareSave?.();
            if (autoSave) setEditing(false);
            await onSave(prepared); setEditing(false);
        }
        catch { setError(true); }
        finally { savingRef.current = false; setSaving(false); }
    };
    const content = typeof children === 'function' ? children(() => { if (autoSave) void commit(); }) : children;
    // Native date input commits its chosen date after React has received the new value.
    useEffect(() => {
        if (active && field.formType === 'DATE' && value !== initialValue.current) void commit();
    }, [active, value]);
    const text = propertyValueText(field, value);
    const loading = autoSave && saving && <span role="status" aria-label={`${field.label}保存中`} className="ml-auto inline-flex shrink-0 items-center"><InlineLoading /></span>;
    const trigger = <SidebarFieldTrigger label={label} aria-label={`${readOnly ? '查看' : '编辑'}${field.label}`}
        readOnly={disabled || readOnly || saving} className="wf-property-trigger"
        onClick={() => { initialValue.current = value; cancelledRef.current = false; setError(false); setEditing(true); }}>
        <span className={sidebarFieldValueTextClass(!text)} title={text}>{text || '—'}</span>{loading}
    </SidebarFieldTrigger>;
    const isChoice = ['SINGLE_SELECT', 'MULTI_SELECT', 'BOOLEAN'].includes(field.formType);
    /* description uses the same modal editing lifecycle as other long fields. */
    const description = field.fieldKey === 'description';
    const validation = validationError && <span className="wf-property-validation" id={`wf-error-${field.fieldKey}`} role="alert">{validationError}</span>;
    return <section className={`wf-property${description ? ' wf-property-description' : ''}${validationError ? ' wf-property-invalid' : ''}`} data-field-key={field.fieldKey} aria-label={`${field.label}属性`} aria-invalid={!!validationError} aria-describedby={validationError ? `wf-error-${field.fieldKey}` : undefined}>
        {description ? <><div className="wf-property-description-label">{label}</div><div role="button" tabIndex={disabled || readOnly || saving ? -1 : 0} aria-disabled={disabled || readOnly || saving} aria-label={`${readOnly ? '查看' : '编辑'}${field.label}`} className={`wf-description-preview${autoSave && saving ? ' wf-description-saving' : ''}`}
            onClick={event => { if (disabled || readOnly || saving) return; event.preventDefault(); initialValue.current = value; cancelledRef.current = false; setError(false); setEditing(true); }}
            onKeyDown={event => { if (!disabled && !readOnly && !saving && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); initialValue.current = value; cancelledRef.current = false; setError(false); setEditing(true); } }}>
            {isRichTextBlank(String(value ?? '')) ? <span className={sidebarFieldValueTextClass(true)}>—</span> : <RichTextHtmlPreview className="rich-text-html-content rich-text-html-content--compact-preview wf-description-preview-content" html={descriptionHtml(String(value ?? ''))} hideCodeCopy />}
            {loading && <span className="wf-description-loading">{loading}</span>}
        </div></> : isChoice ? <SidebarPropertySelect onEditingChange={onEditingChange} closeWhileSaving={autoSave} label={label} name={field.label} readOnly={readOnly} saving={disabled}
            multiple={field.formType === 'MULTI_SELECT'} userOptions={field.optionsSource === 'USERS'}
            value={Array.isArray(value) ? value : value == null ? '' : String(value)}
            options={field.formType === 'BOOLEAN' ? [{ value: 'true', label: '是' }, { value: 'false', label: '否' }] : (field.options || []).map(option => ({ value: option.value, label: option.displayName || option.value, disabled: option.disabled, avatarUrl: option.avatarUrl }))}
            normalize={(next, previous) => {
                const exclusive = field.exclusiveOption;
                return exclusive && Array.isArray(next) && next.includes(exclusive)
                    ? !Array.isArray(previous) || !previous.includes(exclusive) ? [exclusive] : next.filter(item => item !== exclusive)
                    : next;
            }}
            onDraftChange={next => onRestore(field.formType === 'BOOLEAN' ? next === '' ? undefined : next === 'true' : next)}
            onSave={next => onSave(field.formType === 'BOOLEAN' ? next === 'true' : next)} />
        : active && !expanded ? <div ref={editor} className="wf-property-inline" onKeyDownCapture={event => {
            if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); cancel(); }
            if (event.key === 'Enter' && !event.nativeEvent.isComposing) { event.preventDefault(); void commit(); }
        }} onBlur={event => {
            if (field.formType === 'DATE' || event.currentTarget.contains(event.relatedTarget as Node) || isInsideRichTextOverlay(event.relatedTarget)) return;
            void commit();
        }}>
            <SidebarFieldEditor label={label} className="wf-property-editor" innerClassName="wf-property-input-slot">
                <div className="wf-property-input">{content}</div>
                <div className="wf-property-inline-actions" onMouseDown={event => event.preventDefault()}>
                    <button type="button" aria-label="取消" title="取消（Esc）" disabled={disabled || saving} onClick={cancel}><X size={12} /></button>
                    {!autoSave && <button type="button" aria-label={draftOnly ? "确定修改" : "保存"} title={draftOnly ? "确定修改（Enter）" : "保存（Enter）"} disabled={disabled || saving} onClick={() => void commit()}><Check size={12} /></button>}
                </div>
            </SidebarFieldEditor>
            {!autoSave && error && <span className="wf-property-save-error" role="status">保存失败，修改已保留，请重试</span>}
        </div> : trigger}
        {expanded && <Dialog open={active} onOpenChange={open => { if (!open && !disabled) { if (autoSave) void commit(); else cancel(); } }}>
            <Dialog.Content type={description ? "lg" : "md"} title={`编辑${field.label}`} zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
                <Dialog.Body><div ref={editor} onBlur={event => {
                    if (!autoSave || description || field.formType === 'RICH_TEXT' || event.currentTarget.contains(event.relatedTarget as Node) || isInsideRichTextOverlay(event.relatedTarget)) return;
                    if ((event.relatedTarget as Element | null)?.closest('[data-workflow-cancel]')) return;
                    void commit();
                }} className={description ? "wf-description-dialog-editor" : undefined}>{active && content}</div>{error && <p role="status">保存失败，修改已保留，请重试</p>}</Dialog.Body>
                <Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" data-workflow-cancel className="!rounded-full" disabled={disabled || saving} onClick={cancel}>取消</Button>{!autoSave && <Button type="primary" className="!rounded-full" disabled={disabled || saving} onClick={() => void commit()}>{draftOnly ? "确定修改" : "保存"}</Button>}</div></Dialog.Footer>
            </Dialog.Content>
        </Dialog>}
        {autoSave && error && <span className="wf-property-save-error" role="status">保存失败，修改已保留，请重试<button type="button" disabled={saving} onClick={() => void commit()}>重试</button></span>}
        {validation}
        {suggestion}
    </section>;
}
