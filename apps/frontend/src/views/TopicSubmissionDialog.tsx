import { useEffect, useMemo, useState, type CSSProperties, type ReactNode } from 'react';
import { Avatar, Button, Input, NumberInputV2, Select, Switch, Textarea, showNotification } from '@gate/gate-ui';
import { DatePickerDesktop } from '@/ui/DatePicker';


import requiredMarker from '@/assets/svg/figma-required-marker.svg';
import {
    VIBE_SHARE_CATEGORIES,
    VIBE_SHARE_FUNCTIONS,
    FUNCTION_CATEGORY_TONE,
    type VibeShareTopic,
    type VibeShareCategory,
    type VibeShareFunction,
    deleteVibeShareAttachment,
    uploadVibeShareAttachmentPreUpload,
    uploadVibeShareTopicAttachment,
    useCreateVibeShareTopicMutation,
    useUpdateVibeShareTopicMutation,
} from '@/api/vibeShareApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { Dialog, RightDrawer, Tag } from '@/ui';
import { FileUpload, type FileUploadItem } from '@/ui/FileUpload';
import { UserSelect, type UserPickerOption } from '@/ui/UserSelect';
import attachmentIcon from '@/assets/svg/activity-attachment.svg';

const TOPIC_DRAFT_STORAGE_KEY_PREFIX = 'aicp:vibe-share:topic-draft:';



interface TopicDraftAttachment {
    id: string;
    fileName: string;
    contentType: string;
    sizeBytes: number;
}

interface TopicAttachmentItem extends FileUploadItem {
    attachment?: TopicDraftAttachment;
}

interface TopicDraft {
    title: string;
    functionKey: VibeShareFunction | null;
    category: VibeShareCategory | null;
    durationMinutes: number | '';
    speakerIds: string[];
    materialDescription: string;
    integratesCodrive: boolean;
    implemented: boolean;
    needsFollowUp: boolean;
    displayed: boolean;
    draftKey?: string;
    attachments: TopicDraftAttachment[];
}
function getTopicDraftStorageKey(spaceId: string) {
    return `${TOPIC_DRAFT_STORAGE_KEY_PREFIX}${encodeURIComponent(spaceId)}`;
}

function isVibeShareFunction(value: unknown): value is VibeShareFunction {
    return typeof value === 'string' && VIBE_SHARE_FUNCTIONS.includes(value as VibeShareFunction);
}

function isVibeShareCategory(value: unknown): value is VibeShareCategory {
    return typeof value === 'string' && VIBE_SHARE_CATEGORIES.some((option) => option.value === value);
}
function toPositiveInteger(value: unknown): number | '' {
    const parsed = typeof value === 'number' ? value : typeof value === 'string' && value.trim() ? Number(value) : NaN;
    return Number.isInteger(parsed) && parsed > 0 ? parsed : '';
}

function readTopicDraftAttachments(value: unknown): TopicDraftAttachment[] {
    if (!Array.isArray(value)) return [];
    return value.flatMap((item) => {
        if (!item || typeof item !== 'object') return [];
        const attachment = item as Record<string, unknown>;
        if (
            typeof attachment.id !== 'string'
            || typeof attachment.fileName !== 'string'
            || typeof attachment.contentType !== 'string'
            || typeof attachment.sizeBytes !== 'number'
            || !Number.isFinite(attachment.sizeBytes)
            || attachment.sizeBytes < 0
        ) return [];
        return [{
            id: attachment.id,
            fileName: attachment.fileName,
            contentType: attachment.contentType,
            sizeBytes: attachment.sizeBytes,
        }];
    });
}


function readTopicDraft(spaceId: string): TopicDraft | null {
    try {
        const stored = window.localStorage.getItem(getTopicDraftStorageKey(spaceId));
        if (!stored) return null;
        const parsed: unknown = JSON.parse(stored);
        if (!parsed || typeof parsed !== 'object') return null;
        const draft = parsed as Record<string, unknown>;
        return {
            title: typeof draft.title === 'string' ? draft.title : '',
            functionKey: isVibeShareFunction(draft.functionKey) ? draft.functionKey : null,
            category: isVibeShareCategory(draft.category) ? draft.category : null,
            durationMinutes: toPositiveInteger(draft.durationMinutes),
            speakerIds: Array.isArray(draft.speakerIds) ? draft.speakerIds.filter((speakerId): speakerId is string => typeof speakerId === 'string') : [],
            materialDescription: typeof draft.materialDescription === 'string' ? draft.materialDescription : '',
            integratesCodrive: draft.integratesCodrive === true,
            implemented: draft.implemented === true,
            needsFollowUp: draft.needsFollowUp === true,
            displayed: draft.displayed !== false,
            draftKey: typeof draft.draftKey === 'string' && draft.draftKey.trim() ? draft.draftKey : undefined,
            attachments: readTopicDraftAttachments(draft.attachments),
        };
    } catch {
        return null;
    }
}

function saveTopicDraft(spaceId: string, draft: TopicDraft) {
    window.localStorage.setItem(getTopicDraftStorageKey(spaceId), JSON.stringify(draft));
}

function clearTopicDraft(spaceId: string) {
    window.localStorage.removeItem(getTopicDraftStorageKey(spaceId));
}

function createTopicDraftKey(): string {
    try {
        const randomUUID = globalThis.crypto?.randomUUID?.();
        if (randomUUID) return randomUUID;
    } catch {
        // Use the fallback below when Web Crypto is unavailable.
    }
    return 'draft-' + Date.now() + '-' + Math.random().toString(36).slice(2);
}

const MAX_ATTACHMENT_SIZE_BYTES = 50 * 1024 * 1024;
const TOPIC_ATTACHMENT_ACCEPT = '.zip,.html,.htm,.pdf,.md,.markdown,image/*';
const TOPIC_ATTACHMENT_ALLOWED_EXTENSIONS = new Set([
    '.apng', '.avif', '.bmp', '.gif', '.heic', '.heif', '.ico', '.jpeg', '.jpg',
    '.png', '.svg', '.tif', '.tiff', '.webp',
]);

const TOPIC_TITLE_INPUT_STYLES = {
    wrapper: { '--gui-input-suffix-px': '8px' } as CSSProperties,
} as const;

function validateTopicAttachment(file: File): string | null {
    if (file.size > MAX_ATTACHMENT_SIZE_BYTES) return '单个附件不能超过 50 MB';
    const extension = file.name.slice(file.name.lastIndexOf('.')).toLowerCase();
    const isImage = file.type.startsWith('image/') || TOPIC_ATTACHMENT_ALLOWED_EXTENSIONS.has(extension);
    return extension === '.zip' || extension === '.html' || extension === '.htm' || extension === '.pdf' || extension === '.md' || extension === '.markdown' || isImage
        ? null
        : '仅支持 ZIP、HTML、PDF、Markdown 或图片文件';
}

interface TopicSubmissionDialogProps {
    open: boolean;
    spaceId: string;
    onOpenChange: (open: boolean) => void;
    topic?: VibeShareTopic | null;
}

function RequiredLabel({ children }: { children: ReactNode }) {
    return (
        <label className="flex items-center gap-1 text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,var(--app-text))]">
            <img src={requiredMarker} alt="" aria-hidden="true" className="size-1.5" />
            {children}
        </label>
    );
}

function Field({ label, children }: { label: ReactNode; children: ReactNode }) {
    return (
        <div className="flex min-w-0 flex-col gap-1">
            {label}
            {children}
        </div>
    );
}

export function TopicSubmissionDialog({ open, spaceId, topic, onOpenChange }: TopicSubmissionDialogProps) {
    const { data: activeUsers = [], isLoading: isLoadingActiveUsers } = useAllUsersQuery(
        { status: 'ACTIVE', pageSize: 100 },
        { enabled: open && Boolean(spaceId) },
    );
    const createTopic = useCreateVibeShareTopicMutation();
    const updateTopic = useUpdateVibeShareTopicMutation();
    const [title, setTitle] = useState('');
    const [functionKey, setFunctionKey] = useState<VibeShareFunction | null>(null);
    const [category, setCategory] = useState<VibeShareCategory | null>(null);
    const [durationMinutes, setDurationMinutes] = useState<number | ''>('');
    const [speakerIds, setSpeakerIds] = useState<string[]>([]);
    const [materialDescription, setMaterialDescription] = useState('');
    const [attachments, setAttachments] = useState<TopicAttachmentItem[]>([]);
    const [draftKey, setDraftKey] = useState('');
    const [isUploadingAttachments, setIsUploadingAttachments] = useState(false);
    const [integratesCodrive, setIntegratesCodrive] = useState(false);
    const [implemented, setImplemented] = useState(false);
    const [needsFollowUp, setNeedsFollowUp] = useState(false);
    const [displayed, setDisplayed] = useState(true);
    const [confirmOpen, setConfirmOpen] = useState(false);
    const [shareDate, setShareDate] = useState<Date | null>(null);
    const isEditing = Boolean(topic);

    useEffect(() => {
        if (!open) return;
        const draft = topic ? null : readTopicDraft(spaceId);
        setConfirmOpen(false);
        setDraftKey(topic ? '' : draft?.draftKey ?? '');
        setAttachments(topic
            ? (topic.attachments ?? []).map((attachment) => ({
                id: attachment.id,
                file: new File([], attachment.fileName, { type: attachment.contentType }),
                attachment,
            }))
            : !draft?.draftKey ? [] : draft.attachments.map((attachment) => ({
                id: attachment.id,
                file: new File([], attachment.fileName, { type: attachment.contentType }),
                attachment,
            })));
        setTitle(topic?.title ?? draft?.title ?? '');
        setFunctionKey(topic?.function ?? draft?.functionKey ?? null);
        setCategory(topic?.category ?? draft?.category ?? null);
        setDurationMinutes(toPositiveInteger(topic?.durationMinutes ?? draft?.durationMinutes));
        setSpeakerIds(topic?.speakerIds ?? draft?.speakerIds ?? []);
        setMaterialDescription(topic?.materialDescription ?? draft?.materialDescription ?? '');
        setIntegratesCodrive(topic?.integratesCodrive ?? draft?.integratesCodrive ?? false);
        setImplemented(topic?.implemented ?? draft?.implemented ?? false);
        setNeedsFollowUp(topic?.needsFollowUp ?? draft?.needsFollowUp ?? false);
        setDisplayed(topic?.displayed ?? draft?.displayed ?? true);
        setShareDate(topic?.shareDate ? new Date(topic.shareDate) : null);
    }, [open, spaceId, topic]);


    const speakerOptions = useMemo<UserPickerOption[]>(() => {
        const options = new Map<string, UserPickerOption>();
        for (const user of activeUsers) {
            const value = user.id.trim();
            if (!value) continue;
            options.set(value, {
                value,
                label: user.username?.trim() || user.userKey?.trim() || value,
                avatarUrl: user.avatarUrl,
            });
        }
        for (const speaker of topic?.speakers ?? []) {
            const value = speaker.id.trim();
            if (!value || options.has(value)) continue;
            options.set(value, { value, label: speaker.name?.trim() || value });
        }
        return Array.from(options.values());
    }, [activeUsers, topic?.speakers]);
    const removeRemoteAttachments = (items: TopicAttachmentItem[]) => {
        const uploadedItems = items.filter((item) => item.attachment);
        if (uploadedItems.length === 0) return;
        const deletionKey = draftKey;
        void Promise.allSettled(uploadedItems.map((item) => {
            const options = topic
                ? { topicId: topic.id }
                : { spaceId, draftKey: deletionKey };
            if (!topic && !deletionKey) return Promise.resolve();
            return deleteVibeShareAttachment(item.attachment!.id, options);
        })).then((results) => {
            if (results.some((result) => result.status === 'rejected')) {
                showNotification({ type: 'error', message: '附件删除失败，请稍后重试' });
            }
        });
    };

    const uploadSelectedAttachments = async (next: TopicAttachmentItem[]) => {
        const pending = next.filter((item) => !item.attachment);
        if (pending.length === 0) return;
        const nextDraftKey = topic ? '' : draftKey || createTopicDraftKey();
        if (!topic && !draftKey) setDraftKey(nextDraftKey);
        setIsUploadingAttachments(true);
        const results = await Promise.allSettled(pending.map(async (item) => {
            const uploaded = topic
                ? await uploadVibeShareTopicAttachment(topic.id, item.file)
                : await uploadVibeShareAttachmentPreUpload(spaceId, nextDraftKey, item.file);
            return {
                localId: item.id,
                attachment: {
                    id: uploaded.id,
                    fileName: uploaded.fileName,
                    contentType: uploaded.contentType,
                    sizeBytes: uploaded.sizeBytes,
                },
            };
        }));
        const successful = new Map<string, TopicDraftAttachment>();
        const failed = new Set<string>();
        for (const result of results) {
            if (result.status === 'fulfilled') {
                successful.set(result.value.localId, result.value.attachment);
            } else {
                const pendingItem = pending[results.indexOf(result)];
                if (pendingItem) failed.add(pendingItem.id);
            }
        }
        setAttachments((current) => current
            .filter((item) => !failed.has(item.id))
            .map((item) => {
                const attachment = successful.get(item.id);
                return attachment
                    ? { ...item, attachment }
                    : item;
            }));
        if (results.some((result) => result.status === 'rejected')) {
            showNotification({ type: 'error', message: '附件上传失败，请重新选择' });
        }
        setIsUploadingAttachments(false);
    };

    const handleAttachmentsChange = (next: FileUploadItem[]) => {
        const nextItems = next as TopicAttachmentItem[];
        const removed = attachments.filter((item) => !nextItems.some((nextItem) => nextItem.id === item.id));
        setAttachments(nextItems);
        removeRemoteAttachments(removed);
        void uploadSelectedAttachments(nextItems);
    };
    const canSubmit = Boolean(
        spaceId
        && title.trim()
        && functionKey
        && category
        && durationMinutes !== ''
        && durationMinutes > 0
        && Number.isInteger(durationMinutes)
        && speakerIds.length > 0
    );
    const isSaving = createTopic.isPending || updateTopic.isPending;
    const isBusy = isSaving || isUploadingAttachments;

    const clearForm = (deleteRemote = true) => {
        if (deleteRemote) removeRemoteAttachments(attachments);
        clearTopicDraft(spaceId);
        setTitle('');
        setFunctionKey(null);
        setCategory(null);
        setDurationMinutes('');
        setSpeakerIds([]);
        setMaterialDescription('');
        setAttachments([]);
        setDraftKey('');
        setIntegratesCodrive(false);
        setImplemented(false);
        setNeedsFollowUp(false);
        setDisplayed(true);
        setShareDate(null);
    };

    const handleSave = async (submit: boolean) => {
        if (isBusy) return;
        if (!spaceId) {
            showNotification({ type: 'error', message: '未获取到项目空间，无法提报议题' });
            return;
        }
        if (!submit && !title.trim()) {
            showNotification({ type: 'error', message: '请先填写议题名称' });
            return;
        }
        if (submit && !canSubmit) return;

        if (!submit) {
            const draftAttachments = attachments.flatMap((item) => item.attachment ? [item.attachment] : []);
            const persistedDraftKey = draftAttachments.length > 0 ? draftKey || createTopicDraftKey() : undefined;
            if (persistedDraftKey && !draftKey) setDraftKey(persistedDraftKey);
            saveTopicDraft(spaceId, {
                title: title.trim(),
                functionKey,
                category,
                durationMinutes: durationMinutes === '' ? 20 : durationMinutes,
                speakerIds,
                materialDescription: materialDescription.trim(),
                integratesCodrive,
                implemented,
                needsFollowUp,
                displayed,
                draftKey: persistedDraftKey,
                attachments: draftAttachments,
            });
            showNotification({ type: 'success', message: '草稿已保存' });
            onOpenChange(false);
            return;
        }

        try {
            const now = isEditing ? new Date(shareDate!) : new Date();
            const date = [
                now.getFullYear(),
                String(now.getMonth() + 1).padStart(2, '0'),
                String(now.getDate()).padStart(2, '0'),
            ].join('-');
            const normalizedDuration = durationMinutes === '' ? 20 : durationMinutes;
            const attachmentIds = attachments.flatMap((item) => item.attachment ? [item.attachment.id] : []);
            if (!isEditing && attachmentIds.length > 0 && !draftKey) {
                throw new Error('附件草稿标识缺失，请重新选择附件');
            }
            const input = {
                title: title.trim(),
                functionKey: functionKey ?? 'AI',
                shareCategory: category ?? 'ai_product',
                durationMinutes: normalizedDuration,
                speakerIds,
                materialDescription: materialDescription.trim(),
                isCodriveIntegrated: integratesCodrive,
                isDelivered: implemented,
                needsFollowUp,
                isVisible: displayed,
                submit: true,
                shareDate: date,
                ...(!isEditing && attachmentIds.length > 0 ? { attachmentIds, draftKey } : {}),
            };
            if (topic) {
                await updateTopic.mutateAsync({ topicId: topic.id, input: { ...input, spaceId, version: topic.version } });
            } else {
                await createTopic.mutateAsync({ spaceId, ...input });
            }
            showNotification({ type: 'success', message: isEditing ? '议题已更新' : '议题提报成功' });
            clearForm(false);
            onOpenChange(false);
        } catch (error) {
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : '议题保存失败，请稍后重试',
            });
        }
    };
    return (<>
        <RightDrawer open={open} onOpenChange={onOpenChange} width="960px" withOverlay={false} dataNodeId="6107:232313">
            {({ close }) => (
                <div className="flex h-full min-h-0 flex-col bg-[var(--color-layer-1,var(--app-surface))]">
                    <header className="flex shrink-0 items-start justify-between gap-6 border-0 px-8 pb-2 pt-6">
                        <div className="flex min-w-0 flex-col items-start">
                            <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{isEditing ? '编辑议题' : '议题提报'}</h2>
                        </div>
                        <button type="button" aria-label="关闭议题详情" onClick={close} disabled={isBusy} className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-[var(--color-cmpt-button-soft)] p-0 text-[var(--color-icon-icon-secondary)] disabled:cursor-not-allowed">
                            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M10.0058 8.94238L15.6593 3.2889L16.7205 4.3501L11.067 10.0036L16.7205 15.6571L15.6593 16.7183L10.0058 11.0648L4.3466 16.724L3.2854 15.6636L8.94458 10.0041L3.2854 4.3444L4.3466 3.2832L10.0058 8.94238Z" fill="currentColor" /></svg>
                        </button>
                    </header>
                    <div className="min-h-0 flex-1 overflow-y-auto px-8 pb-6 pt-4">
                        <div className="flex flex-col gap-6 pt-2">
                            {
                                isEditing ? (
                                    <div className="flex flex-col gap-4">
                                        <div className="grid grid-cols-2 gap-4">
                                            <Field label={<RequiredLabel>议题名称</RequiredLabel>}>
                                                <Input aria-label="议题名称" value={title} maxLength={80} placeholder="请输入" rightSection={<span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{title.length}/80</span>} onChange={(event) => setTitle(event.currentTarget.value)} classNames={{ input: '!h-10 !rounded-[6px]' }} styles={TOPIC_TITLE_INPUT_STYLES} disabled={isSaving} />
                                            </Field>
                                            <Field label={<RequiredLabel>分享人</RequiredLabel>}>
                                                <UserSelect options={speakerOptions} selectedIds={speakerIds} onSelectedIdsChange={setSpeakerIds} placeholder="请选择" nothingFound="暂无可选分享人" loading={isLoadingActiveUsers} disabled={isSaving || !spaceId} className="h-10 w-full max-w-full" />
                                            </Field>
                                        </div>
                                        <div className="grid grid-cols-2 gap-4">
                                            <Field label={<RequiredLabel>所属职能</RequiredLabel>}>
                                                <Select aria-label="所属职能" value={functionKey} data={VIBE_SHARE_FUNCTIONS} placeholder="请选择" onChange={(value: string | null) => setFunctionKey(value as VibeShareFunction | null)} classNames={{ input: '!h-10 !rounded-[6px]' }} disabled={isSaving} />
                                            </Field>
                                            <Field label={<RequiredLabel>分享日期</RequiredLabel>}>
                                                <DatePickerDesktop aria-label="分享日期" locale="zh-CN" value={shareDate} onChange={setShareDate} zIndex={1005} withinPortal />
                                            </Field>
                                        </div>
                                        <div className="grid grid-cols-2 gap-4">
                                            <Field label={<RequiredLabel>分享类别</RequiredLabel>}>
                                                <Select aria-label="分享类别" value={category} data={VIBE_SHARE_CATEGORIES} placeholder="请选择" onChange={(value: string | null) => setCategory(value as VibeShareCategory | null)} classNames={{ input: '!h-10 !rounded-[6px]' }} disabled={isSaving} />
                                            </Field>
                                            <Input.Wrapper label={<RequiredLabel>分享时长</RequiredLabel>}>
                                                <NumberInputV2 aria-label="分享时长" value={durationMinutes} placeholder="请输入" min={1} allowDecimal={false} onChange={(value) => setDurationMinutes(toPositiveInteger(value))} disabled={isSaving} />
                                            </Input.Wrapper>
                                        </div>
                                    </div>
                                ) : (
                                    <div className="flex flex-col gap-4">
                                        <div className="grid grid-cols-2 gap-4">
                                            <Field label={<RequiredLabel>议题名称</RequiredLabel>}>
                                                <Input aria-label="议题名称" value={title} maxLength={80} placeholder="请输入" rightSection={<span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{title.length}/80</span>} onChange={(event) => setTitle(event.currentTarget.value)} classNames={{ input: '!h-10 !rounded-[6px]' }} styles={TOPIC_TITLE_INPUT_STYLES} disabled={isSaving} />
                                            </Field>
                                            <Field label={<RequiredLabel>所属职能</RequiredLabel>}>
                                                <Select aria-label="所属职能" value={functionKey} data={VIBE_SHARE_FUNCTIONS} placeholder="请选择" onChange={(value: string | null) => setFunctionKey(value as VibeShareFunction | null)} classNames={{ input: '!h-10 !rounded-[6px]' }} disabled={isSaving} />
                                            </Field>
                                        </div>
                                        <div className="grid grid-cols-2 gap-4">
                                            <Field label={<RequiredLabel>分享类别</RequiredLabel>}>
                                                <Select aria-label="分享类别" value={category} data={VIBE_SHARE_CATEGORIES} placeholder="请选择" onChange={(value: string | null) => setCategory(value as VibeShareCategory | null)} classNames={{ input: '!h-10 !rounded-[6px]' }} disabled={isSaving} />
                                            </Field>
                                            <Input.Wrapper label={<RequiredLabel>分享时长</RequiredLabel>}>
                                                <NumberInputV2 aria-label="分享时长" value={durationMinutes} placeholder="请输入" min={1} allowDecimal={false} onChange={(value) => setDurationMinutes(toPositiveInteger(value))} disabled={isSaving} />
                                            </Input.Wrapper>
                                        </div>
                                        <div className="grid grid-cols-2 gap-4">
                                            <Field label={<RequiredLabel>分享人</RequiredLabel>}>
                                                <UserSelect options={speakerOptions} selectedIds={speakerIds} onSelectedIdsChange={setSpeakerIds} placeholder="请选择" nothingFound="暂无可选分享人" loading={isLoadingActiveUsers} disabled={isSaving || !spaceId} className="h-10 w-full max-w-full" />
                                            </Field>
                                        </div>
                                    </div>
                                )
                            }
                            <div className="flex flex-col gap-1"><label className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">材料链接/内容说明</label><Textarea aria-label="材料链接或内容说明" value={materialDescription} maxLength={1000} showLimitText resize="none" minRows={5} placeholder="粘贴飞书文档、Wiki、演示稿链接，或写下分享提纲与希望大家带走的结论。" onChange={(event) => setMaterialDescription(event.currentTarget.value)} classNames={{ container: '!rounded-[8px] !bg-[var(--color-cmpt-input,var(--app-surface-alt))] !pb-0', input: '!h-[108px] !min-h-[108px] !rounded-[8px] !bg-transparent' }} disabled={isSaving} /></div>
                            <div className="flex flex-col gap-1"><label className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">附件</label><FileUpload value={attachments} onChange={handleAttachmentsChange} accept={TOPIC_ATTACHMENT_ACCEPT} maxCount={5} title="点击选择附件" description="支持 ZIP、HTML、PDF、Markdown 或图片文件，最多 5 个，单个不超过 50 MB" className="topic-submission-upload" validateFile={validateTopicAttachment} onValidationError={(_file, message) => showNotification({ type: 'error', message })} disabled={isBusy} /></div>
                            {isEditing ? (
                                <div className="grid grid-cols-4 gap-4">{[
                                    ['是否接入CoDrive', integratesCodrive, setIntegratesCodrive],
                                    ['是否已落地', implemented, setImplemented],
                                    ['是否后续跟进', needsFollowUp, setNeedsFollowUp],
                                    ['是否展示', displayed, setDisplayed],
                                ].map(([label, checked, setChecked]) => <div key={label as string} className="flex min-w-0 items-center justify-between gap-3 rounded-xl border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-4"><span className="min-w-0 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{label as string}</span><Switch checked={checked as boolean} onChange={(event) => (setChecked as (value: boolean) => void)(event.currentTarget.checked)} disabled={isSaving} size={16} /></div>)}</div>
                            ) : null}
                        </div>
                    </div>
                    <footer className="flex h-[88px] shrink-0 items-start justify-end gap-3 px-8 pb-8 pt-4"><Button type="secondary" h={40} px={24} radius={99} disabled={isBusy} onClick={() => clearForm()}>清空</Button>{!isEditing ? <Button type="secondary" h={40} px={24} radius={99} loading={isSaving} disabled={isBusy} onClick={() => handleSave(false)}>保存草稿</Button> : null}<Button type="primary" h={40} px={24} radius={99} loading={isSaving} disabled={!canSubmit || isBusy} onClick={() => setConfirmOpen(true)}>{isEditing ? '保存修改' : '提交议题'}</Button></footer>
                </div>
            )}
        </RightDrawer>
        <Dialog open={confirmOpen} onOpenChange={setConfirmOpen}>
            <Dialog.Content type="md" withCloseButton>
                <Dialog.Header className="flex h-[74px] w-full items-start px-8 pb-4 pt-8">
                    <h2 className="m-0 flex-1 text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">预览</h2>
                </Dialog.Header>
                <Dialog.Body className="flex flex-col gap-5">
                    <section className="flex w-full flex-col gap-4">
                        <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">实时预览</span>
                        <div className="flex w-full flex-col gap-3">
                            <span className="text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{title || '未填写分享题目'}</span>
                            <div className="flex w-full flex-wrap items-center gap-6">
                                <div className="flex items-center gap-1 text-[13px] leading-[1.3] text-[var(--color-icon-icon-secondary,var(--app-text-muted))]">
                                    <div className="flex items-center">
                                        {speakerIds.slice(0, 2).map((speakerId) => {
                                            const speaker = speakerOptions.find((option) => option.value === speakerId);
                                            return <Avatar key={speakerId} size={16} src={speaker?.avatarUrl} name={speaker?.label ?? speakerId} rounded className="-mr-1 border border-[var(--color-bg-primary,var(--app-surface))]" />;
                                        })}
                                    </div>
                                    <span>{speakerIds.map((speakerId) => speakerOptions.find((option) => option.value === speakerId)?.label ?? speakerId).join(', ') || '未选择分享人'}</span>
                                </div>
                            </div>
                        </div>
                    </section>
                    <section className="flex w-full flex-col gap-4">
                        <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">分享材料</span>
                        <div className="flex w-full flex-col gap-3">
                            <span className="text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">分享结论展示：{materialDescription.trim() || '未填写材料链接或内容说明'}</span>
                            {attachments.length > 0 ? <div className="flex items-center gap-1 text-[13px] leading-[1.3] text-[var(--color-icon-icon-secondary,var(--app-text-muted))]"><img src={attachmentIcon} alt="" aria-hidden="true" className="size-4" /><span>{attachments.length}个附件</span></div> : null}
                        </div>
                    </section>
                    <div className="flex items-center gap-2">
                        {functionKey ? <Tag variant="category" tone={FUNCTION_CATEGORY_TONE[functionKey]}>{functionKey}</Tag> : null}
                        {category ? <Tag variant="category" tone="teal">{VIBE_SHARE_CATEGORIES.find((item) => item.value === category)?.label ?? category}</Tag> : null}
                        {durationMinutes !== '' ? <Tag variant="category" tone="green">{durationMinutes}分钟</Tag> : null}
                    </div>
                    <div className="flex w-full items-start gap-2 rounded-lg bg-[var(--color-bg-secondary,#fafafa)] p-3">
                        <svg aria-hidden="true" className="mt-0.5 size-[18px] shrink-0" width="18" height="18" viewBox="0 0 18 18" fill="none" xmlns="http://www.w3.org/2000/svg">
                            <g id="icon_shineupon">
                                <path id="union" d="M10.875 16.4253H7.125V15.0747H10.875V16.4253ZM9 1.57471C12.2723 1.57471 14.9253 4.22771 14.9253 7.5C14.9253 9.70927 13.7152 11.6335 11.9253 12.6519V13.5C11.9253 13.8728 11.6228 14.1753 11.25 14.1753H6.75C6.37721 14.1753 6.07471 13.8728 6.07471 13.5V12.6519C4.28478 11.6335 3.07471 9.70927 3.07471 7.5C3.07471 4.22771 5.72771 1.57471 9 1.57471ZM9 2.92529C6.4733 2.92529 4.42529 4.9733 4.42529 7.5C4.42529 9.32372 5.4928 10.8994 7.04004 11.6345C7.27515 11.7464 7.42529 11.9835 7.42529 12.2439V12.8247H10.5747V12.2439C10.5747 11.9835 10.7248 11.7464 10.96 11.6345C12.5072 10.8994 13.5747 9.32372 13.5747 7.5C13.5747 4.9733 11.5267 2.92529 9 2.92529Z" fill="currentColor"/>
                            </g>
                        </svg>
                        <div className="flex min-w-0 flex-1 flex-col gap-1"><span className="text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">让题目更有吸引力</span><span className="text-[12px] leading-[1.5] text-[var(--color-text-text-secondary,var(--app-text-muted))]">尽量写清场景、方法和结果，例如“如何用 X 将 Y 提升 30%”。</span></div>
                    </div>
                </Dialog.Body>
                <Dialog.Footer className="flex w-full justify-end gap-3 px-8 pb-8 pt-4"><Button type="secondary" h={40} px={20} radius={99} onClick={() => setConfirmOpen(false)}>取消</Button><Button type="primary" h={40} px={20} radius={99} loading={isSaving} onClick={() => { setConfirmOpen(false); void handleSave(true); }}>确定</Button></Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    </>);
}
