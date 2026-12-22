import { feedbackValidationMessage, notifyFeedbackValidation } from './feedbackValidation';
import { FEEDBACK_SOURCES, feedbackCreationAttributeError, feedbackSiteValues } from './feedbackAttributeChoices';
import { useEffect, useRef, useState } from 'react';
import { IconPaperclip } from '@/ui/icons';
import { Alert, Button, Select } from '@gate/gate-ui';
import { createFeedback, type FeedbackCreateInput, type FeedbackDetail, type FeedbackUserInfo, type FeedbackSource } from '@/api/feedbackApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { uploadActivityAttachment } from '@/api/projectMaterialsApi';
import { REQUIREMENT_ATTACHMENT_MAX_COUNT, REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY } from '@/api/attachmentApi';
import { REQUIREMENT_ATTACHMENT_ACCEPT, REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES, REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB, isAllowedRequirementAttachmentFile } from '@/views/requirement-lifecycle/requirementAttachmentModel';
import { RichTextEditor, type RichTextEditorHandle } from '@/components/rich-text-editor';
import { SectionHeaderTitle } from '@/ui/SectionHeaderTitle';
import { DrawerClose } from '@/ui/DrawerClose';
import { CountedInput, REQUIREMENT_CREATE_BODY_CLASS_NAME, REQUIREMENT_CREATE_FOOTER_CLASS_NAME, REQUIREMENT_CREATE_HEADER_CLASS_NAME, REQUIREMENT_CREATE_LEFT_CLASS_NAME, REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME, REQUIREMENT_CREATE_TITLE_CLASS_NAME } from '@/views/requirement-create/createRequirementFormLayout';
import { buildFormDraftKey, clearFormDraft } from '@/utils/formDraft';
import { FeedbackAttributeFields, EMPTY_FEEDBACK_ATTRIBUTES } from './FeedbackAttributeFields';
import { FEEDBACK_USER_INFO_LABELS } from './feedbackUserInfoLabels';
import { clearFeedbackCreateAttempt, feedbackCreateFingerprint, readFeedbackCreateAttempt, rememberFeedbackCreateAttempt, type FeedbackCreateAttempt } from './feedbackCreateDraft';
import { feedbackWriteFailureStatus } from './feedbackWriteAttempt';
import { FeedbackSidebarGroup, FeedbackSidebarSelectField, FeedbackSidebarTextField } from './FeedbackCreateSidebarFields';

type FileBinding = { id: string; name: string };
function descriptionPresent(value: string): boolean {
    const element = document.createElement('div'); element.innerHTML = value;
    return Boolean(element.textContent?.trim() || element.querySelector('img,video'));
}

export function FeedbackCreatePanel({ spaceId, currentUserId, onClose, onCreated }: { spaceId?: string | null; currentUserId: string; onClose: () => void; onCreated: (detail: FeedbackDetail) => void }) {
    const [selectedSpace, setSelectedSpace] = useState(spaceId ?? '');
    const spaces = useSpacesQuery({ status: 'ACTIVE' }, !spaceId);
    if (!selectedSpace) return <div className="flex flex-col gap-4 p-6"><SectionHeaderTitle title="新建反馈" /><Select aria-label="反馈所属空间" data={(spaces.data?.list ?? []).map((space) => ({ value: space.id, label: space.name }))} disabled={spaces.isPending} onChange={(value: string | null) => setSelectedSpace(value ?? '')} placeholder="请选择所属空间" />{spaces.isError ? <Alert type="error" title="空间加载失败"><Button type="text" size="sm" onClick={() => void spaces.refetch()}>重试</Button></Alert> : null}<Button type="secondary" size="sm" onClick={onClose}>取消</Button></div>;
    return <FeedbackCreateForm key={`${currentUserId}:${selectedSpace}`} spaceId={selectedSpace} currentUserId={currentUserId} onClose={onClose} onCreated={onCreated} />;
}

export function FeedbackCreateForm({ spaceId, currentUserId, onClose, onCreated }: { spaceId: string; currentUserId: string; onClose: () => void; onCreated: (detail: FeedbackDetail) => void }) {
    const [input, setInput] = useState<FeedbackCreateInput>(() => ({ spaceId, feedbackType: 'issue', title: '', description: '', businessId: '', attributes: { ...EMPTY_FEEDBACK_ATTRIBUTES }, userInfo: {} }));
    const [files, setFiles] = useState<FileBinding[]>([]);
    const pending = useRef<FeedbackCreateAttempt | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const fileInput = useRef<HTMLInputElement>(null);
    const richTextRef = useRef<RichTextEditorHandle>(null);
    const preparing = useRef(false);
    const busyRef = useRef(false);
    useEffect(() => {
        clearFormDraft(buildFormDraftKey('feedback-create', [currentUserId, spaceId]));
        pending.current = readFeedbackCreateAttempt(currentUserId, spaceId);
    }, [currentUserId, spaceId]);
    const disabled = busy;
    const run = async (request: FeedbackCreateInput, fingerprint: string) => {
        if (busyRef.current) return;
        const previous = readFeedbackCreateAttempt(currentUserId, spaceId) ?? pending.current;
        const attempt = previous?.fingerprint === fingerprint ? previous : { key: crypto.randomUUID(), fingerprint };
        const clearAttempt = () => {
            clearFeedbackCreateAttempt(currentUserId, spaceId, attempt);
            pending.current = null;
        };
        busyRef.current = true; setBusy(true); setError(''); pending.current = attempt;
        rememberFeedbackCreateAttempt(currentUserId, spaceId, attempt);
        try {
            const result = await createFeedback(request, attempt.key);
            clearAttempt(); onCreated(result.detail);
        } catch (failure) {
            const status = feedbackWriteFailureStatus(failure);
            if (status && status >= 400 && status < 500) clearAttempt();
            const message = feedbackValidationMessage(failure, '创建失败，请检查资料、候选和附件有效性');
            notifyFeedbackValidation(message); setError('');
        } finally { busyRef.current = false; setBusy(false); }
    };
    const submit = async () => {
        if (disabled || preparing.current) return;
        if (input.title.trim().length > 300) { setError(''); notifyFeedbackValidation('名称最多 300 字'); return; }
        const missing = [
            !input.title.trim() && '名称', !descriptionPresent(input.description) && '描述',
            !feedbackSiteValues(input.attributes.site).length && '所属站点', !input.businessId && '主导业务线',
            !input.attributes.clientTypes.length && '所属端',
            !input.attributes.tagIds.length && '反馈单打标',
            input.feedbackType === 'suggestion' && !input.feedbackSource && '反馈来源',
        ].filter(Boolean);
        if (missing.length) { setError(''); notifyFeedbackValidation(`请补充：${missing.join('、')}`); return; }
        const attributeError = feedbackCreationAttributeError(input.attributes);
        if (attributeError) { setError(''); notifyFeedbackValidation(attributeError); return; }
        preparing.current = true;
        setBusy(true);
        try {
            const description = await richTextRef.current!.getHtmlAfterUploads();
            const request = { ...input, feedbackSource: input.feedbackType === 'suggestion' ? input.feedbackSource : undefined, description, attributes: { ...input.attributes, site: feedbackSiteValues(input.attributes.site) }, attachmentIds: files.map((file) => file.id) };
            await run(request, await feedbackCreateFingerprint(request));
        } catch (failure) { setError(failure instanceof Error ? failure.message : '图片上传失败，请重试后创建'); }
        finally { preparing.current = false; setBusy(false); }
    };
    const upload = async (file: File) => {
        if (disabled || busyRef.current) return;
        if (files.length >= REQUIREMENT_ATTACHMENT_MAX_COUNT || file.size > REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES || !isAllowedRequirementAttachmentFile(file)) { setError(`附件沿用需求限制：最多 ${REQUIREMENT_ATTACHMENT_MAX_COUNT} 个，单个不超过 ${REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB}MB，并使用支持的格式`); return; }
        busyRef.current = true; setBusy(true); setError('');
        try { const uploaded = await uploadActivityAttachment(file, { category: REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY }); setFiles((previous) => [...previous, { id: uploaded.storage_object_id, name: uploaded.file_name }]); }
        catch (failure) { setError(failure instanceof Error ? failure.message : '上传失败，请重试'); }
        finally { busyRef.current = false; setBusy(false); }
    };
    return <>
        <div className="requirement-create-content flex h-full min-h-0 flex-col overflow-hidden bg-[var(--color-bg-primary)]">
        <header className={REQUIREMENT_CREATE_HEADER_CLASS_NAME}>
            <h2 className={REQUIREMENT_CREATE_TITLE_CLASS_NAME}>新建反馈</h2>
            <DrawerClose ariaLabel="关闭新建反馈" className="!h-[28px] !w-[28px] !rounded-full" onClick={onClose} />
        </header>
        <div className={REQUIREMENT_CREATE_BODY_CLASS_NAME}>
            <div className="requirement-create-columns flex h-full min-h-0 gap-0">
                <main className={`requirement-create-main ${REQUIREMENT_CREATE_LEFT_CLASS_NAME}`}>
                    <div className={`${REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME} flex flex-col gap-6 pr-6`}>
                        {error ? <Alert type="error" title={error}>当前填写内容已保留。</Alert> : null}
                        <label className="flex flex-col gap-2 text-[13px]">
                            <span><span className="mr-1 text-[var(--color-text-error,#f7594b)]">*</span>反馈标题</span>
                            <CountedInput aria-label="新反馈名称" maxLength={300} value={input.title} disabled={disabled} placeholder="请输入反馈标题" onChange={(event) => { const title = event.currentTarget.value; setInput((previous) => ({ ...previous, title })); }} />
                        </label>
                        <section className="flex flex-col gap-2">
                            <div className="text-[13px]"><span className="mr-1 text-[var(--color-text-error,#f7594b)]">*</span>反馈描述</div>
                            <RichTextEditor ref={richTextRef} value={input.description} onChange={(description) => setInput((previous) => ({ ...previous, description }))} disabled={disabled} minHeight={320} placeholder="请描述用户反馈的背景与内容" />
                        </section>
                        <section aria-label="新反馈附件" className="flex flex-wrap items-center gap-2">
                            {files.map((file) => <span key={file.id} className="inline-flex items-center gap-1 rounded border border-[var(--color-line-divider-strong)] px-2 py-1 text-xs">{file.name}<Button type="text" size="xxs" disabled={disabled} aria-label={`移除 ${file.name}`} onClick={() => setFiles((previous) => previous.filter((entry) => entry.id !== file.id))}>移除</Button></span>)}
                            <input hidden ref={fileInput} type="file" accept={REQUIREMENT_ATTACHMENT_ACCEPT} onChange={(event) => { const file = event.currentTarget.files?.[0]; event.currentTarget.value = ''; if (file) void upload(file); }} />
                            <button type="button" aria-label="添加附件" title="添加附件" disabled={disabled} className="flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-button-soft)] disabled:cursor-not-allowed" onClick={() => fileInput.current?.click()}><IconPaperclip size={16} stroke={1.5} aria-hidden /></button>
                            <span className="text-xs text-[var(--color-text-text-tertiary)]">最多 {REQUIREMENT_ATTACHMENT_MAX_COUNT} 个，单个 ≤ {REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB}MB</span>
                        </section>
                    </div>
                </main>
                <aside aria-label="反馈属性" className="requirement-create-sidebar box-border h-full min-h-0 w-[284px] shrink-0 overflow-x-hidden overflow-y-auto border-0 border-l [border-left-style:solid] [border-left-color:var(--color-line-border-subtle)] p-4 [scrollbar-gutter:stable]">
                    <div className="flex flex-col items-start gap-6">
                        <FeedbackAttributeFields
                            variant="sidebar"
                            spaceId={spaceId} businessId={input.businessId} attributes={input.attributes} disabled={disabled}
                            typeField={<FeedbackSidebarSelectField label="反馈类型" required value={input.feedbackType} options={[{ value: 'suggestion', label: '建议单' }, { value: 'issue', label: '问题单' }]} disabled={disabled} onChange={(value) => { if (value === 'suggestion' || value === 'issue') setInput((previous) => ({ ...previous, feedbackType: value, feedbackSource: undefined, participants: undefined })); }} />}
                            onBusinessChange={(businessId) => setInput((previous) => ({ ...previous, businessId, participants: undefined }))}
                            onChange={(attributes) => setInput((previous) => ({ ...previous, attributes }))}
                        />
                        {input.feedbackType === 'suggestion' ? <FeedbackSidebarGroup title="反馈来源"><FeedbackSidebarSelectField label="反馈来源" required value={input.feedbackSource ?? ''} options={FEEDBACK_SOURCES.map(value => ({ value, label: value }))} disabled={disabled} onChange={value => setInput(previous => ({ ...previous, feedbackSource: value as FeedbackSource }))} /></FeedbackSidebarGroup> : null}
                        <FeedbackSidebarGroup title="用户信息">
                            {(Object.keys(FEEDBACK_USER_INFO_LABELS) as Array<keyof FeedbackUserInfo>).map((key) => <FeedbackSidebarTextField key={key} dateTime={key === 'occurredAt'} label={FEEDBACK_USER_INFO_LABELS[key]} ariaLabel={`新反馈 ${FEEDBACK_USER_INFO_LABELS[key]}`} value={input.userInfo[key] ?? ''} disabled={disabled} onChange={(value) => setInput((previous) => ({ ...previous, userInfo: { ...previous.userInfo, [key]: value } }))} />)}
                        </FeedbackSidebarGroup>
                    </div>
                </aside>
            </div>
            <footer className={REQUIREMENT_CREATE_FOOTER_CLASS_NAME}>
                <Button type="secondary" size="md" h={40} onClick={onClose}>取消</Button>
                <Button type="primary" size="md" h={40} disabled={disabled} onClick={submit}>创建反馈</Button>
            </footer>
        </div>
    </div></>;
}
