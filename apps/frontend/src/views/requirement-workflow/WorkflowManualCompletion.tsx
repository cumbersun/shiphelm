import { useWorkflowLarkLink } from './useWorkflowLarkLink';
import { requiredFormErrors, serverFormErrors } from './formValidation';
import './formValidation.css';
import { useWorkflowFieldOptions, changeWorkflowField } from './useWorkflowFieldOptions';
import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Tooltip, Input, Select, SearchMultiSelect, showNotification } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import { IconPlus, IconTrash } from '@/ui/icons';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { RichTextEditor, type RichTextEditorHandle } from '@/components/RichTextEditor';
import { request, type ApiRequestError } from '@/utils/request';
import { useUploadRequirementArtifactMutation, useCreateRequirementArtifactLinkMutation, useDeleteRequirementArtifactMutation, useRequirementArtifactsQuery, invalidateRequirementCollectionQueries } from '@/api/requirementApi';
import { scheduleActivityTimelineRefresh } from '@/api/activityApi';
import { openWorkflowDocument, WorkflowDocumentPreviewModal } from './WorkflowDocumentPreview';
import type { DocumentMaterial } from './runtimeApi';
import { DocumentTypeIcon } from '../local-conversation/DocumentTypeIcon';
import '@/components/execution-workspace/ArtifactSurface.css';
import type { RequirementArtifactItem } from '@/api/requirementApi';
import type { WorkItem } from '@/types/requirementWorkflow';
import { MAX_ARTIFACT_UPLOAD_SIZE_BYTES, getArtifactUploadFormat } from '../requirement-lifecycle/artifactUpload';
import type { FormValue, RuntimeField } from './runtimeApi';
import './manualCompletion.css';

interface ManualGroup { id: string; title: string; fields: RuntimeField[]; values: Record<string, FormValue> }
interface ManualView { publicationId: string; baseHash: string; groups: ManualGroup[]; requiresDocument: boolean }
interface CompletionRequest { idempotencyKey: string; publicationId: string; baseHash: string; values: Record<string, Record<string, FormValue>>; artifactIds: string[] }

export function WorkflowManualCompletion({ workItem, projectId, onCompleted }: { workItem: WorkItem; projectId?: string; onCompleted: () => void }) {
    const [open, setOpen] = useState(false);
    return <><Tooltip label="人工确认" position="bottom" withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><button type="button" className="task-detail-icon-button" aria-label="人工完成任务" onClick={() => setOpen(true)}><IconPlus size={16} aria-hidden /></button></Tooltip>{open && <ManualCompletionDialog workItem={workItem} projectId={projectId} onCompleted={onCompleted} onClose={() => setOpen(false)} />}</>;
}
export function ManualCompletionDialog({ workItem, projectId, onClose, onCompleted }: { workItem: WorkItem; projectId?: string; onClose: () => void; onCompleted?: () => void }) {
    const alreadyCompleted = workItem.status === 'completed';
    const url = `/api/work-items/${workItem.id}/workflow/manual-completion`;
    const client = useQueryClient();
    const query = useQuery({ queryKey: ['workflow-manual-completion', workItem.id], queryFn: async () => (await request.get<ManualView>(url)).data, staleTime: 0, gcTime: 0, refetchOnWindowFocus: false, retry: false });
    const artifacts = useRequirementArtifactsQuery(workItem.requirementId, { workItemId: workItem.id, artifactType: 'FINAL' });
    const upload = useUploadRequirementArtifactMutation(workItem.requirementId);
    const createLink = useCreateRequirementArtifactLinkMutation(workItem.requirementId);
    const deleteArtifact = useDeleteRequirementArtifactMutation(workItem.requirementId);
    const [values, setValues] = useState<CompletionRequest['values']>();
    const [base, setBase] = useState<ManualView>();
    const [added, setAdded] = useState<RequirementArtifactItem[]>([]);
    const [removedIds, setRemovedIds] = useState<Set<string>>(new Set());
    const [deleteTarget, setDeleteTarget] = useState<RequirementArtifactItem & { id: string }>();
    const [preview, setPreview] = useState<DocumentMaterial>();
    // When the parent focus trap resumes, return to the document instead of its first button.
    const [previewFocusId, setPreviewFocusId] = useState<string>();
    const [previewHost, setPreviewHost] = useState<HTMLDivElement | null>(null);
    const [showLink, setShowLink] = useState(false);
    const fileInput = useRef<HTMLInputElement>(null);
    const { link, setLink, title: linkTitle, setTitle: setLinkTitle, hint, reset } = useWorkflowLarkLink(showLink);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
    const [attachmentError, setAttachmentError] = useState('');
    const [linkError, setLinkError] = useState('');
    const [uploadError, setUploadError] = useState('');
    const [deleteError, setDeleteError] = useState('');
    const [failedUpload, setFailedUpload] = useState<File>();
    const formElement = useRef<HTMLDivElement>(null);
    const focusErrors = useRef(false);
    useEffect(() => {
        if (busy || !focusErrors.current) return;
        focusErrors.current = false;
        const region = formElement.current?.querySelector<HTMLElement>('[data-manual-error=true]');
        region?.scrollIntoView?.({ block: 'nearest', behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
        const control = region?.querySelector<HTMLElement>('input[aria-invalid=true], textarea[aria-invalid=true], [contenteditable=true]')
            ?? region?.querySelector<HTMLElement>('input:not([type=hidden]):not([hidden]):not(:disabled), textarea:not(:disabled)')
            ?? region?.querySelector<HTMLElement>('button:not(:disabled), [role=combobox]');
        control?.focus({ preventScroll: true });
    }, [busy, fieldErrors, attachmentError, linkError, uploadError]);
    const [uncertain, setUncertain] = useState(false);
    const pending = useRef<CompletionRequest>();
    const locked = useRef(false);
    const editors = useRef(new Map<string, RichTextEditorHandle>());
    useEffect(() => {
        if (query.data && !query.isFetching && !base) {
            setBase(query.data);
            setValues(Object.fromEntries(query.data.groups.map(group => [group.id, Object.fromEntries(group.fields.map(field => [field.fieldKey, group.values[field.fieldKey] ?? (field.formType === 'MULTI_SELECT' ? [] : field.formType === 'BOOLEAN' ? false : '')]))])));
        }
    }, [query.data, query.isFetching, base]);
    const documents = [...added, ...(artifacts.data?.artifacts || [])].map(a => ({ ...a, id: a.artifactId || a.id || '' })).filter((a, i, all) => a.id && !removedIds.has(a.id) && all.findIndex(b => b.id === a.id) === i);
    useEffect(() => { if (documents.length) setAttachmentError(''); }, [documents.length]);
    const run = async (operation: () => Promise<void>, target: 'form' | 'link' | 'upload' | 'delete' = 'form') => {
        if (locked.current) return;
        const setFeedback = target === 'link' ? setLinkError : target === 'upload' ? setUploadError : target === 'delete' ? setDeleteError : setError;
        locked.current = true; setBusy(true); setFeedback('');
        try { await operation(); } catch (e) {
            const message = e instanceof Error ? e.message : '操作失败，请重试';
            const titleLookupFailed = target === 'link' && !linkTitle.trim()
                && /^(lark |get tenant_access_token:)/i.test(message);
            setFeedback(titleLookupFailed ? '无法读取飞书文档标题，请手动填写链接名称后保存' : message);
            if (target === 'link' || target === 'upload') focusErrors.current = true;
        }
        finally { locked.current = false; setBusy(false); }
    };
    const fieldOptions = useWorkflowFieldOptions(workItem.requirementId, base?.groups.flatMap(group => group.fields) ?? [], Object.assign({}, ...Object.values(values ?? {})));
    const change = (_group: string, field: string, value: FormValue) => {
        const current = Object.assign({}, ...Object.values(values ?? {}));
        const combined = changeWorkflowField(current, field, value);
        setValues(Object.fromEntries(Object.entries(values ?? {}).map(([id, fields]) => [id, Object.fromEntries(Object.keys(fields).map(key => [key, combined[key]]))])));
        setFieldErrors(errors => {
            const next = { ...errors };
            for (const key of Object.keys(errors)) {
                if (current[key] === combined[key]) continue;
                delete next[key];
                Object.assign(next, requiredFormErrors(fieldOptions.fields.filter(item => item.fieldKey === key), combined));
            }
            return next;
        });
    };
    const submit = () => run(async () => {
        if (!base || !values) return;
        if (!pending.current) {
            const next = structuredClone(values);
            for (const [key, editor] of editors.current) {
                const [group, field] = JSON.parse(key) as [string, string];
                try { next[group][field] = await editor.getHtmlAfterUploads(); }
                catch (e) {
                    setFieldErrors({ [field]: e instanceof Error ? e.message : '描述内容处理失败，请重试' });
                    focusErrors.current = true; return;
                }
            }
            const errors = requiredFormErrors(fieldOptions.fields, Object.assign({}, ...Object.values(next)));
            const unaddedLink = Boolean(link.trim());
            setFieldErrors(errors);
            setAttachmentError('');
            setLinkError(unaddedLink ? '请先添加已填写的链接，或清空链接输入框' : '');
            if (unaddedLink) setShowLink(true);
            if (Object.keys(errors).length || unaddedLink) {
                focusErrors.current = true;
                return;
            }
            pending.current = { idempotencyKey: crypto.randomUUID(), publicationId: base.publicationId, baseHash: base.baseHash, values: next, artifactIds: documents.map(d => d.id) };
        }
        try { await request.post(url, pending.current, { skipErrorToast: true }); }
        catch (e) {
            const status = (e as ApiRequestError & { status?: number }).status;
            if (status && status < 500) {
                pending.current = undefined; setUncertain(false);
                const apiError = e as ApiRequestError;
                const errors = apiError.fieldErrors ?? serverFormErrors(fieldOptions.fields, apiError.message);
                const visibleErrors = Object.fromEntries(Object.entries(errors ?? {}).filter(([key]) => fieldOptions.fields.some(field => field.fieldKey === key)));
                if (Object.keys(visibleErrors).length) {
                    setFieldErrors(visibleErrors); focusErrors.current = true; return;
                }
                if (['DOCUMENT_REQUIRED', 'ARTIFACT_NOT_FOUND'].includes(apiError.executionCode ?? '')) {
                    setAttachmentError(apiError.message); focusErrors.current = true; return;
                }
            }
            else setUncertain(true);
            throw e;
        }
        await Promise.all([client.invalidateQueries({ queryKey: ['workflow-step'] }), client.invalidateQueries({ queryKey: ['task-workflow', workItem.id] }), client.invalidateQueries({ queryKey: ['tasks'] }), client.invalidateQueries({ queryKey: ['work-item', workItem.id] }), client.invalidateQueries({ queryKey: ['workbench'] }), client.invalidateQueries({ queryKey: ['work-items'] }), client.invalidateQueries({ queryKey: ['requirement', workItem.requirementId] })]);
        invalidateRequirementCollectionQueries(client);
        scheduleActivityTimelineRefresh(client, 'requirement', workItem.requirementId);
        showNotification({ type: 'success', message: alreadyCompleted ? '修改已保存' : '任务已完成人工提交' }); onClose(); onCompleted?.();
    });
    const openAttachment = (d: RequirementArtifactItem) => {
        const id = d.artifactId || d.id || '';
        const kind = d.artifact_kind?.toUpperCase() === 'LINK' ? 'LINK' : 'FILE';
        openWorkflowDocument({ materialId: id, outputRecordId: id, contentVersion: String(d.updatedAt || 1), sourceType: 'REQUIREMENT_ARTIFACT', sourceRunId: '', outputId: '', type: 'FILE', title: d.name, selected: true,
            manualArtifact: { id, requirementId: workItem.requirementId, kind, fileName: d.fileName || d.name, title: d.name, url: d.source_url, version: String(d.updatedAt || 1) } }, material => { setPreviewFocusId(id); setPreview(material); });
    };
    const disabled = busy || uncertain;
    const remove = () => {
        if (!deleteTarget || disabled) return;
        const target = deleteTarget;
        void run(async () => {
            await deleteArtifact.mutateAsync(target.id);
            // Keep stale query responses from restoring a successfully deleted card.
            setRemovedIds(current => new Set(current).add(target.id));
            setAdded(current => current.filter(item => (item.artifactId || item.id) !== target.id));
            setDeleteTarget(undefined);
            showNotification({ type: 'success', message: target.artifact_kind?.toUpperCase() === 'LINK' ? '链接已删除' : '文档已删除' });
        }, 'delete');
    };
    const uploadFile = (file: File) => void run(async () => {
        setFailedUpload(undefined);
        if (file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES) throw new Error('文件不能超过 100 MiB');
        setFailedUpload(file); const result = await upload.mutateAsync({ file, nodeId: workItem.requirementNodeId, workItemId: workItem.id, artifactType: 'FINAL', title: file.name, format: getArtifactUploadFormat(file.name) || 'binary' }); if (!result.artifact_id) throw new Error('上传结果缺少文档标识，请刷新核对'); const id = result.artifact_id; setAdded(current => [...current, { id, name: file.name, fileName: file.name, format: getArtifactUploadFormat(file.name), artifact_kind: 'FILE' }]);
        setFailedUpload(undefined);
    }, 'upload');
    // Keep the preview host at document.body so the task drawer cannot trap its stacking order.
    // Gate forwards Mantine options at runtime. Allow only this preview portal
    // through the parent scroll lock, and let the preview own focus / Escape until closed.
    const previewOverlayOptions = { trapFocus: !preview, closeOnEscape: !preview, removeScrollProps: { shards: previewHost ? [previewHost] : [] } };
    return <><Dialog open onOpenChange={open => { if (!open && !disabled && !deleteTarget && !preview) onClose(); }}><Dialog.Content {...previewOverlayOptions} title={alreadyCompleted ? "人工确认" : "人工完成任务"} type="lg" styles={{ header: { paddingBottom: 12 }, body: { paddingTop: 0 } }} zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
        <Dialog.Body><div className="wf-manual-completion" ref={formElement}>
            <p className="wf-manual-completion-intro">{alreadyCompleted ? "任务已完成，可补充或修正信息和文档。保存不会重复完成任务。" : "填写当前 Workflow 配置的信息并添加文档后，可直接完成任务。"}</p>
            {query.isLoading && <p role="status">正在加载表单…</p>}
            {query.isError && <div role="alert">表单加载失败。<Button type="secondary" onClick={() => void query.refetch()}>重试</Button></div>}
            {fieldOptions.error && <p role="alert">字段选项加载失败。<button onClick={() => void fieldOptions.retry()}>重试</button></p>}
            {base && values && base.groups.map(group => <section key={group.id}><h3>{group.title || '核对信息'}</h3>{group.fields.map(rawField => {
                const field = fieldOptions.fields.find(field => field.fieldKey === rawField.fieldKey) ?? rawField;
                const value = values[group.id][field.fieldKey];
                const id = `manual-${group.id}-${field.fieldKey}`;
                const validationError = fieldErrors[field.fieldKey];
                const validationProps = { 'aria-invalid': Boolean(validationError), 'aria-describedby': validationError ? `${id}-error` : undefined };
                const rich = field.fieldKey === 'description' || field.formType === 'RICH_TEXT';
                return <div className="wf-manual-completion-field" key={field.fieldKey} data-manual-error={!!validationError}><label htmlFor={id}>{field.required && <span aria-hidden>* </span>}{field.label}</label><div><div className={validationError ? 'wf-form-control-invalid' : undefined} {...validationProps}>
                    {rich ? <div id={id} role="group" aria-label={field.label}><RichTextEditor ref={editor => { const key = JSON.stringify([group.id, field.fieldKey]); if (editor) editors.current.set(key, editor); else editors.current.delete(key); }} value={String(value ?? '')} onChange={v => change(group.id, field.fieldKey, v)} disabled={disabled} projectId={projectId} minHeight={84} /></div>
                    : field.formType === 'BOOLEAN' ? <Select invalid={!!validationError} {...validationProps} id={id} aria-label={field.label} data={[{ value: 'true', label: '是' }, { value: 'false', label: '否' }]} value={String(value)} allowDeselect={false} disabled={disabled} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 1} onChange={(v: string | null) => change(group.id, field.fieldKey, v === 'true')} />
                    : field.optionsSource && field.formType === 'MULTI_SELECT' ? <SearchMultiSelect {...validationProps} aria-label={field.label} data={field.options?.map(option => ({ value: option.value, label: option.displayName, disabled: option.disabled })) ?? []} value={Array.isArray(value) ? value : []} disabled={disabled || fieldOptions.loading || fieldOptions.error} withSearchBox withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 1} onChange={next => change(group.id, field.fieldKey, next)} />
                    : field.formType === 'MULTI_SELECT' ? <div role="group" aria-label={field.label}>{field.options?.map(option => <label className="wf-manual-completion-option" key={option.value}><input type="checkbox" disabled={disabled || option.disabled} checked={Array.isArray(value) && value.includes(option.value)} onChange={e => { const old = Array.isArray(value) ? value : []; const next = e.target.checked ? option.value === field.exclusiveOption ? [option.value] : [...old.filter(v => v !== field.exclusiveOption), option.value] : old.filter(v => v !== option.value); change(group.id, field.fieldKey, next); }} />{option.displayName}</label>)}</div>
                    : field.options?.length ? <Select invalid={!!validationError} {...validationProps} id={id} aria-label={field.label} disabled={disabled || Boolean(field.optionsSource && (fieldOptions.loading || fieldOptions.error))} value={String(value ?? '')} data={field.options.map(o => ({ value: o.value, label: o.displayName, disabled: o.disabled }))} allowDeselect={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 1} onChange={(v: string | null) => change(group.id, field.fieldKey, v || '')} />
                    : <Input invalid={!!validationError} {...validationProps} id={id} aria-label={field.label} disabled={disabled} htmlType={field.formType === 'DATE' ? 'date' : 'text'} value={String(value ?? '')} onChange={e => change(group.id, field.fieldKey, e.currentTarget.value)} />}
                </div>{validationError && <span className="wf-property-validation" id={`${id}-error`} role="alert">{validationError}</span>}</div></div>;
            })}</section>)}
            <section className="wf-manual-attachments" data-manual-error={!!attachmentError} aria-describedby={attachmentError ? 'manual-attachments-error' : undefined}>
                {attachmentError && <span className="wf-property-validation" id="manual-attachments-error" role="alert">{attachmentError}</span>}
                {artifacts.isError && <p role="alert">文档加载失败，请重试。<Button type="secondary" onClick={() => void artifacts.refetch()}>重试</Button></p>}
                {(['FILE', 'LINK'] as const).map(kind => {
                    const isLink = kind === 'LINK';
                    const items = documents.filter(d => (d.artifact_kind?.toUpperCase() === 'LINK') === isLink);
                    return <section key={kind} className="wf-manual-attachment-section" data-manual-error={!isLink && !!uploadError} aria-label={isLink ? '链接' : '文档'}>
                        <div className="wf-manual-attachment-heading"><h3>{isLink ? '链接' : '文档'}</h3><button type="button" className="wf-manual-add" aria-label={isLink ? '添加链接入口' : '添加文档入口'} aria-expanded={isLink ? showLink : undefined} disabled={disabled || !base} onClick={() => isLink ? setShowLink(!showLink) : fileInput.current?.click()}><IconPlus size={16} aria-hidden /></button></div>
                        {items.length > 0 && <div className="wf-manual-attachment-grid">{items.map(d => <article key={d.id} className="workspace-artifact-card wf-manual-attachment-card" role="button" tabIndex={0} data-autofocus={previewFocusId === (d.artifactId || d.id) ? true : undefined} onClick={() => openAttachment(d)} onKeyDown={event => { if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); openAttachment(d); } }}>
                            <DocumentTypeIcon kind={d.artifact_kind} name={d.name} fileName={d.fileName} format={d.format} />
                            <div className="wf-manual-attachment-info"><span title={d.name}>{d.name}</span><small>{isLink ? 'Lark 链接 · 已添加' : '文档 · 已上传'}</small></div>
                            <button type="button" className="wf-manual-add wf-manual-delete" aria-label={`删除${isLink ? '链接' : '文档'}：${d.name}`} title={isLink ? '删除链接' : '删除文档'} disabled={disabled} onClick={event => { event.stopPropagation(); setDeleteError(''); setDeleteTarget(d); }}><IconTrash size={16} aria-hidden /></button>
                        </article>)}</div>}
                        {isLink && showLink && <div className="wf-manual-link-editor" data-manual-error={!!linkError}>
                <Input aria-label="链接名称" placeholder="链接名称" value={linkTitle} disabled={disabled} onChange={e => setLinkTitle(e.currentTarget.value)} />
                <Input invalid={!!linkError} aria-invalid={!!linkError} aria-describedby={linkError ? 'manual-link-error' : undefined} className={linkError ? 'wf-form-control-invalid' : undefined} aria-label="Lark 文档链接" placeholder="Lark / 飞书文档链接" value={link} disabled={disabled} onChange={e => { setLink(e.currentTarget.value); setLinkError(''); }} />
                {hint && !linkError && <span className="wf-note" role="status">{hint}</span>}
                {linkError && <span className="wf-property-validation" id="manual-link-error" role="alert">{linkError}</span>}
                <Button type="secondary" disabled={disabled || !base || !link.trim()} onClick={() => void run(async () => { const result = await createLink.mutateAsync({ nodeId: workItem.requirementNodeId, workItemId: workItem.id, artifactType: 'FINAL', title: linkTitle.trim() || undefined, url: link.trim() }); const id = result.artifactId || result.id; if (!id) throw new Error('链接保存结果缺少标识'); setAdded(current => [...current, { ...result, id, name: result.name || linkTitle || link, artifact_kind: 'LINK', source_url: link.trim() }]); reset(); setShowLink(false); }, 'link')}>添加链接</Button>
                        </div>}
                        {!isLink && <>
                            {uploadError && <span className="wf-property-validation" role="alert">{uploadError}{failedUpload && <Button type="secondary" disabled={disabled} onClick={() => uploadFile(failedUpload)}>重试上传</Button>}</span>}
                            <input ref={fileInput} hidden aria-label="上传文档" type="file" disabled={disabled || !base} onChange={e => { const file = e.currentTarget.files?.[0]; e.currentTarget.value = ''; if (!file) return; uploadFile(file); }} />
                        </>}
                    </section>;
                })}
                <p>文档和链接选填。已添加的文档和链接会保存在当前任务，关闭弹窗不会删除。</p>
            </section>
        </div></Dialog.Body><Dialog.Footer><div className="wf-manual-completion-footer">{error && <p className="wf-manual-completion-error" role="alert">{error}</p>}<Button type="secondary" disabled={disabled} onClick={onClose}>取消</Button><Button type="primary" disabled={busy || !base || !values || artifacts.isLoading || artifacts.isError} onClick={() => void submit()}>{busy ? '正在处理…' : uncertain ? (alreadyCompleted ? '重试保存' : '重试完成任务') : alreadyCompleted ? '保存修改' : '完成任务'}</Button></div></Dialog.Footer>
    </Dialog.Content></Dialog>
    <DangerConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={open => { if (!open && !busy) { setDeleteTarget(undefined); setDeleteError(''); } }}
        title={deleteTarget?.artifact_kind?.toUpperCase() === 'LINK' ? '删除链接' : '删除文档'}
        description={deleteError || (deleteTarget ? `确认从当前任务删除「${deleteTarget.name}」？` : '')}
        confirmText={deleteError ? '重试删除' : '删除'}
        cancelText="取消"
        loading={busy}
        onConfirm={remove}
        zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 1}
    />{createPortal(<div ref={setPreviewHost} />, document.body)}{preview && previewHost && <WorkflowDocumentPreviewModal url={url} material={preview} portalTarget={previewHost} onClose={() => setPreview(undefined)} />}</>;
}
