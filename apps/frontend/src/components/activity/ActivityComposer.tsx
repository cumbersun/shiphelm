import { useCallback, useEffect, useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { Avatar, Button, Checkbox, Tooltip, showNotification } from '@gate/gate-ui';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { InlineLoading, PopupMenu } from '@/ui';
import { IconCheck as Check, IconChevronDown as ChevronDown, IconPaperclip as Paperclip, IconArrowUp, IconSend, IconX, IconCircleXFilled, IconLoader2 } from '@/ui/icons';
import { ACTIVITY_COMMENT_CONTENT_MAX_LENGTH, type ActivityAttachment, type ActivityAttachmentInput, type ActivityCollabPublishInput, type ActivityCollabTargets, type ActivityMentionUser, type ActivityObjectType } from '@/api/activityApi';
import {
    ActivityRichTextEditor,
    type ActivityEditorHandle,
    type ActivityUploadingAttachment,
} from './ActivityRichTextEditor';
import type { ActivityEditorPayload } from './activityEditorPayload';
import { ensureActivityAttachmentsAreDraft } from './activityAttachmentDraft';
import { useActivitySendMode, type ActivitySendMode } from './activitySendMode';
import {
    clearActivityComposerDraft,
    readActivityComposerDraft,
    saveActivityComposerDraft,
} from './activityComposerDraft';

export type ActivityComposerSubmission = ActivityEditorPayload & ActivityCollabPublishInput & {
    retainedAttachmentIds?: string[];
    /** 编辑时保留的已有附件；@Abee 需要完整对象去换下载地址，不能只传 id。 */
    retainedAttachments?: ActivityAttachment[];
};

export type ActivityComposerProps = {
    collabTargets?: ActivityCollabTargets;
    objectType: ActivityObjectType;
    objectId: string;
    currentUser?: { name?: string; avatarUrl?: string };
    disabled?: boolean;
    submitting?: boolean;
    compact?: boolean;
    compactVariant?: 'default' | 'task-progress';
    autoFocus?: boolean;
    placeholder?: string;
    maxCharacters?: number;
    value?: string;
    existingAttachments?: ActivityAttachment[];
    editing?: boolean;
    fetchMentions?: (query: string) => Promise<ActivityMentionUser[]>;
    /** Abee 思考/流式期间置灰 @ 列表中的 Abee。 */
    abeeMentionDisabled?: boolean;
    /** Embedded readers without the Abee chat bridge can hide the virtual mention. */
    abeeMentionEnabled?: boolean;
    onSubmit: (payload: ActivityComposerSubmission) => Promise<void>;
    /** 编辑器内容变化（含 @ 提及），供父级检测 @Abee 等。 */
    onChange?: (payload: ActivityEditorPayload) => void;
    onCancel?: () => void;
    className?: string;
    /** Drop the tab-style top rule; parent section spacing already separates the composer. */
    flush?: boolean;
    /** Optional presentation controls for embedded composers; defaults preserve existing Moments UI. */
    hideAvatar?: boolean;
    toolbarLeading?: ReactNode;
    editorLeading?: ReactNode;
    /** Overrides the spacing between an embedded leading control and the editor. */
    editorGapClassName?: string;
    iconOnlySubmit?: boolean;
    /** Keeps an embedded toolbar on one 32px row without affecting standard composers. */
    compactFooter?: boolean;
    /** Extra spacing classes for an embedded composer action row. */
    footerClassName?: string;
    /**
     * 本地草稿的 storage key（`buildActivityComposerDraftKey`）。
     * 只有主输入框会传：回复和编辑态不存草稿。
     */
    draftKey?: string;
};

function CommentPlaneIcon({ className }: { className?: string }) { return <IconSend aria-hidden className={className} size={20} stroke={1.7} />; }
function ThreadSendIcon({ className }: { className?: string }) { return <IconArrowUp aria-hidden className={className} size={16} stroke={1.7} />; }
function ComposerSendIcon({ className }: { className?: string }) { return <IconArrowUp aria-hidden className={className} size={16} stroke={1.7} />; }
function ComposerCancelIcon({ className }: { className?: string }) { return <IconX aria-hidden className={className} size={16} stroke={1.7} />; }
function ComposerClearIcon({ className }: { className?: string }) { return <IconCircleXFilled aria-hidden className={className} size={14} />; }
function AttachmentCloseIcon() { return <IconX aria-hidden size={8} stroke={2} />; }
function AttachmentUploadingIcon({ className }: { className?: string }) { return <IconLoader2 aria-hidden className={className} size={16} stroke={1.7} />; }

const initialPayload: ActivityEditorPayload = {
    content: '',
    contentFormat: 'markdown',
    mentionedUserIds: [],
    attachments: [],
    limenMediaAttachments: [],
    plainTextLength: 0,
    isEmpty: true,
    isOverLimit: false,
    canSubmit: false,
};

const EMPTY_ATTACHMENTS: ActivityAttachment[] = [];

/** 草稿落盘的防抖时长，够盖住连续输入即可 */
const DRAFT_SAVE_DEBOUNCE_MS = 500;

function SendModeMenu({ mode, onChange, disabled }: {
    mode: ActivitySendMode;
    onChange: (mode: ActivitySendMode) => void;
    disabled: boolean;
}) {
    const modifier = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl';
    const options = [
        { key: 'enter' as const, label: 'Enter 发送', hint: 'Shift + Enter 换行' },
        { key: 'mod-enter' as const, label: `${modifier} + Enter 发送`, hint: 'Enter 换行' },
    ];
    const selected = options.find(option => option.key === mode)!;
    return (
        <PopupMenu disabled={disabled}>
            <PopupMenu.Trigger>
                <button type="button" className="activity-composer__send-mode" aria-label="切换发送方式" title={`${selected.hint}，点击切换发送方式`} disabled={disabled}>
                    <span>{selected.label}</span><ChevronDown aria-hidden size={12} />
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content
                side="top" align="end" size="sm" aria-label="发送方式"
                classNames={{ item: 'activity-composer__send-option', icon: 'activity-composer__send-option-check' }}
                menu={options.map(option => ({
                    key: option.key,
                    icon: <Check aria-hidden size={14} style={{ visibility: mode === option.key ? 'visible' : 'hidden' }} />,
                    label: <span><span>{option.label}</span><small>{option.hint}</small></span>,
                    onClick: () => onChange(option.key),
                }))}
            />
        </PopupMenu>
    );
}

function sameAttachmentList(left: ActivityAttachment[], right: ActivityAttachment[]) {
    return left.length === right.length && left.every((item, index) => item.id === right[index]?.id);
}

function mergeSubmitAttachments(
    payloadAttachments: ActivityAttachmentInput[],
    fileAttachments: ActivityAttachmentInput[],
): ActivityAttachmentInput[] {
    const merged = new Map<string, ActivityAttachmentInput>();
    for (const item of [...payloadAttachments, ...fileAttachments]) {
        if (item.storageObjectId) {
            merged.set(item.storageObjectId, item);
        }
    }
    return [...merged.values()];
}

/** Top-level Moments comment composer. The parent owns network mutation and permission state. */
export function ActivityComposer({
    objectType,
    objectId,
    currentUser,
    disabled = false,
    submitting = false,
    compact = false,
    compactVariant = 'default',
    autoFocus = false,
    placeholder,
    maxCharacters,
    value,
    existingAttachments,
    editing = false,
    fetchMentions,
    abeeMentionDisabled = false,
    abeeMentionEnabled = true,
    onSubmit,
    onChange,
    onCancel,
    className,
    flush = false,
    hideAvatar = false,
    toolbarLeading,
    editorLeading,
    editorGapClassName,
    iconOnlySubmit = false,
    compactFooter = false,
    footerClassName,
    collabTargets,
    draftKey,
}: ActivityComposerProps) {
    const editorRef = useRef<ActivityEditorHandle | null>(null);
    const composerBoxRef = useRef<HTMLDivElement | null>(null);
    const submitInFlight = useRef(false);
    const [selectedCollab, setSelectedCollab] = useState<string>();
    const collabAttempt = useRef<{ fingerprint: string; id: string; attachments?: ActivityAttachmentInput[] }>();
    const targetChatIds = collabTargets?.state === 'bound' ? collabTargets.groups.map((group) => group.chatId).sort() : [];
    const collabKey = JSON.stringify([objectType, objectId, ...targetChatIds]);
    const syncChecked = !editing && targetChatIds.length > 0 && selectedCollab === collabKey;
    useEffect(() => {
        setSelectedCollab(undefined);
        collabAttempt.current = undefined;
    }, [collabKey]);
    const [sendMode, setSendMode] = useActivitySendMode();
    // 只在挂载时读一次：草稿是初始内容，之后完全交给编辑器，不做受控回灌。
    // 发送成功 / 点清空后必须置空 —— 那两处会 bump editorNonce 重挂编辑器，
    // 草稿正文还留着就会被当成初始内容重新注入。
    const [restoredDraft, setRestoredDraft] = useState(() => (draftKey ? readActivityComposerDraft(draftKey) : null));
    const restoredAttachmentsRef = useRef(false);
    const [payload, setPayload] = useState<ActivityEditorPayload>(initialPayload);
    const [fileAttachments, setFileAttachments] = useState<ActivityAttachmentInput[]>([]);
    const [uploadingAttachments, setUploadingAttachments] = useState<ActivityUploadingAttachment[]>([]);
    const nextAttachments = existingAttachments ?? EMPTY_ATTACHMENTS;
    const [retainedAttachments, setRetainedAttachments] = useState<ActivityAttachment[]>(nextAttachments);

    useEffect(() => {
        setRetainedAttachments((current) => (
            sameAttachmentList(current, nextAttachments) ? current : nextAttachments
        ));
    }, [nextAttachments]);
    const [editorNonce, setEditorNonce] = useState(0);

    const measureComposerLines = useCallback(() => {
        const box = composerBoxRef.current;
        if (!box?.closest('[data-activity-composer-dock]')) return;
        const editor = box.querySelector<HTMLElement>('.ProseMirror');
        if (!editor || box.getBoundingClientRect().width === 0) return;
        // Measure at the compact width before paint, so expanding the editor cannot
        // make wrapped text shrink and repeatedly toggle between the two layouts.
        box.dataset.multiline = 'false';
        const lineHeight = Number.parseFloat(getComputedStyle(editor).lineHeight) || 18;
        box.dataset.multiline = String(editor.getBoundingClientRect().height > lineHeight + 2);
    }, []);

    useLayoutEffect(() => {
        measureComposerLines();
    }, [measureComposerLines, payload, editorNonce]);

    useEffect(() => {
        const box = composerBoxRef.current;
        if (!box?.closest('[data-activity-composer-dock]') || typeof ResizeObserver === 'undefined') return;
        let lastWidth = -1;
        const observer = new ResizeObserver(([entry]) => {
            if (!entry || entry.contentRect.width === lastWidth) return;
            lastWidth = entry.contentRect.width;
            measureComposerLines();
        });
        observer.observe(box);
        // Images can change height without changing the Markdown or container width.
        box.addEventListener('load', measureComposerLines, true);
        return () => {
            observer.disconnect();
            box.removeEventListener('load', measureComposerLines, true);
        };
    }, [compact, measureComposerLines]);

    const handlePayloadChange = useCallback((next: ActivityEditorPayload) => {
        setPayload(next);
        onChange?.(next);
    }, [onChange]);

    const handleSubmit = async () => {
        if (!payload.canSubmit || disabled || submitting || submitInFlight.current || uploadingAttachments.length > 0) return;
        submitInFlight.current = true;
        try {
            let attachments = mergeSubmitAttachments(payload.attachments, fileAttachments);
            let sync: ActivityCollabPublishInput | undefined;
            if (syncChecked) {
                const fingerprint = JSON.stringify([collabKey, payload.content, payload.mentionedUserIds, attachments]);
                if (collabAttempt.current?.fingerprint !== fingerprint) {
                    collabAttempt.current = { fingerprint, id: createRuntimeUuid() };
                }
                const attempt = collabAttempt.current;
                // Replaying the same publish request must preserve the attachment IDs.
                if (!attempt.attachments) {
                    try {
                        attempt.attachments = await ensureActivityAttachmentsAreDraft(attachments, { objectType, objectId });
                    } catch (error) {
                        showNotification({ type: 'error', message: error instanceof Error ? error.message : '附件准备失败，请重试' });
                        throw error;
                    }
                }
                attachments = attempt.attachments;
                sync = { clientRequestId: attempt.id, collabSync: { targetChatIds } };
            }
            await onSubmit({
                ...payload,
                ...sync,
                attachments,
                retainedAttachmentIds: retainedAttachments.map((attachment) => attachment.id),
                retainedAttachments,
            });
        } catch {
            submitInFlight.current = false;
            return;
        }
        setSelectedCollab(undefined);
        collabAttempt.current = undefined;
        if (draftKey) clearActivityComposerDraft(draftKey);
        setRestoredDraft(null);
        editorRef.current?.clearContent();
        setPayload(initialPayload);
        onChange?.(initialPayload);
        setFileAttachments([]);
        setEditorNonce((nonce) => nonce + 1);
        setUploadingAttachments([]);
        submitInFlight.current = false;
    };

    const removeFileAttachment = (storageObjectId: string) => {
        editorRef.current?.removeFileAttachment(storageObjectId);
    };
    const removeExistingAttachment = (attachmentId: string) => {
        setRetainedAttachments((attachments) => attachments.filter((attachment) => attachment.id !== attachmentId));
    };
    const showAttachmentList = retainedAttachments.length > 0 || fileAttachments.length > 0 || uploadingAttachments.length > 0;
    const cancelUploadingAttachment = (attachment: ActivityUploadingAttachment) => {
        attachment.cancelUpload();
    };

    // 草稿写入：依赖变化后延迟 500ms，effect 的 cleanup 天然形成 debounce
    const draftSnapshot = { content: payload.content, attachments: fileAttachments };
    const draftSnapshotRef = useRef(draftSnapshot);
    draftSnapshotRef.current = draftSnapshot;
    useEffect(() => {
        if (!draftKey) return;
        const timer = window.setTimeout(() => {
            saveActivityComposerDraft(draftKey, draftSnapshotRef.current);
        }, DRAFT_SAVE_DEBOUNCE_MS);
        return () => window.clearTimeout(timer);
    }, [draftKey, payload.content, fileAttachments]);

    // 卸载时补写一次：debounce 还没到点就切页面 / 关抽屉的话，最后那几个字会丢
    useEffect(() => {
        if (!draftKey) return;
        return () => saveActivityComposerDraft(draftKey, draftSnapshotRef.current);
    }, [draftKey]);

    const effectiveMaxCharacters = maxCharacters ?? ACTIVITY_COMMENT_CONTENT_MAX_LENGTH;
    const hasCustomPresentation = hideAvatar
        || toolbarLeading !== undefined
        || editorLeading !== undefined
        || editorGapClassName !== undefined
        || iconOnlySubmit
        || compactFooter
        || footerClassName !== undefined;
    /** 有内容才算「输入中」：描边转深、露出清空按钮（Figma 5597-1038） */
    const hasDraft = !payload.isEmpty || fileAttachments.length > 0 || uploadingAttachments.length > 0;

    const handleClear = () => {
        if (draftKey) clearActivityComposerDraft(draftKey);
        setRestoredDraft(null);
        // 不动 editorNonce：换 key 会重挂编辑器从而失焦，clearContent 已清干净内容和附件
        editorRef.current?.clearContent();
        setPayload(initialPayload);
        onChange?.(initialPayload);
        setFileAttachments([]);
        setUploadingAttachments([]);
    };

    const handleBoxClick = (event: MouseEvent<HTMLDivElement>) => {
        if (disabled || submitting || event.defaultPrevented || event.button !== 0) return;
        const target = event.target;
        if (!(target instanceof Element) || !event.currentTarget.contains(target)) return;
        // 只接管框内留白；编辑器自行处理光标、选区和菜单，操作控件保持原有焦点。
        if (target.closest('.activity-editor, button, a, input, textarea, select, label, [role="button"], [role="combobox"], [role="menuitem"], [contenteditable]')) return;
        editorRef.current?.focus();
    };



    const attachmentButton = (
        <Tooltip label="添加附件">
            <button type="button" className="activity-composer__attach" aria-label="上传附件" disabled={disabled || submitting}
                onClick={() => editorRef.current?.openAttachmentPicker()}>
                <Paperclip aria-hidden size={16} strokeWidth={1.5} />
            </button>
        </Tooltip>
    );
    const footerTools = (
        <div className="activity-composer__footer-tools">
            {attachmentButton}
            <span className={['activity-composer__counter', payload.isOverLimit ? 'activity-composer__counter--over' : null].filter(Boolean).join(' ')}>
                <output aria-live="polite">{payload.plainTextLength}/{effectiveMaxCharacters}</output>
            </span>
        </div>
    );
    const sendModeMenu = !editing ? <SendModeMenu mode={sendMode} onChange={setSendMode} disabled={disabled || submitting} /> : null;

    const collabGroupNames = collabTargets?.groups.map((group) => group.name).join('、');
    const syncOption = !editing && collabTargets ? (
        <div className="activity-composer__sync flex min-w-0 items-center gap-1.5 px-2 text-[11px] leading-[16px] text-[var(--color-text-text-secondary)]">
            {targetChatIds.length > 0 ? (
                <>
                    <div className="shrink-0 whitespace-nowrap">
                        <Checkbox label="同步至协作群" checked={syncChecked} size={12} radius={4} textSize={11} gap={4}
                            styles={{ inner: { alignSelf: 'center', transform: 'none' }, labelWrapper: { lineHeight: 'inherit' } }}
                            disabled={disabled || submitting}
                            onChange={(event) => setSelectedCollab(event.currentTarget.checked ? collabKey : undefined)} />
                    </div>
                    <span className="min-w-0 truncate" title={collabGroupNames}>{collabGroupNames}</span>
                </>
            ) : collabTargets.state === 'unbound' ? (
                <span>{objectType === 'feedback' ? '可将评论同步至协作群，请联系管理员配置协作群' : '可将评论同步至协作群，请优先绑定协作群'}</span>
            ) : <span>暂时无法读取协作群</span>}
        </div>
    ) : null;

    if (compact) {
        return (
            <div className={[
                'activity-composer activity-composer--thread flex min-h-[28px]',
                // 回复使用独立底部工具行，编辑保留原有紧凑操作布局。
                editing ? 'items-end gap-2' : 'activity-composer--reply items-stretch gap-2',
                className,
            ].filter(Boolean).join(' ')} data-has-draft={!editing && hasDraft ? true : undefined}>
                <div className="activity-composer__thread-input flex min-w-0 flex-1 items-start gap-2 pt-[4px]">
                    {editing ? null : (
                        <Avatar
                            className="activity-composer__thread-avatar"
                            autoContrast
                            name={currentUser?.name ?? '当前用户'}
                            rounded
                            size={20}
                            src={currentUser?.avatarUrl}
                        />
                    )}
                    <div className="flex min-w-0 flex-1 flex-col gap-2">
                        {showAttachmentList ? <AttachmentCards attachments={fileAttachments} existingAttachments={retainedAttachments} uploadingAttachments={uploadingAttachments} onCancelUpload={cancelUploadingAttachment} onRemove={removeFileAttachment} onRemoveExisting={removeExistingAttachment} /> : null}
                        <div className={[
                            'flex min-w-0 flex-1 flex-col',
                            editorLeading ? editorGapClassName ?? '!gap-1' : null,
                        ].filter(Boolean).join(' ') || undefined}>
                        {editorLeading}
                        <div className="relative min-w-0">
                        <ActivityRichTextEditor
                            abeeMentionDisabled={abeeMentionDisabled}
                            abeeMentionEnabled={abeeMentionEnabled}
                            autoFocus={autoFocus}
                            className={[
                                'min-h-[24px] min-w-0 flex-1',
                                editing
                                    ? 'activity-editor--editing !rounded-[12px] !border !border-solid !border-[var(--color-line-border-subtle,#f2f3f4)] !bg-[var(--color-bg-secondary,#f7f8f9)]'
                                    : undefined,
                            ].filter(Boolean).join(' ')}
                            compact
                            hideEmptyCounter={compactVariant === 'task-progress'}
                            disabled={disabled || submitting}
                            maxCharacters={maxCharacters}
                            fetchMentions={fetchMentions}
                            key={`thread-${editorNonce}-${placeholder ?? ''}`}
                            objectId={objectId}
                            objectType={objectType}
                            placeholder={placeholder}
                            sendMode={editing ? 'mod-enter' : sendMode}
                            showCounter={editing}
                            value={value}
                            onChange={handlePayloadChange}
                            onFileAttachmentsChange={setFileAttachments}
                            onAttachmentUploadsChange={setUploadingAttachments}
                            onEditorReady={(editor) => { editorRef.current = editor; }}
                            onSubmit={() => void handleSubmit()}
                        />
                        {editing && hasDraft ? (
                            <button
                                aria-label="清空内容"
                                /* top 11px：12px 内边距 + 半行高 9 - 半个 20px 按钮 = 与第一行文字同中线 */
                                className="absolute right-3 top-[11px] flex size-5 items-center justify-center text-[var(--color-text-text-tertiary)] disabled:cursor-not-allowed disabled:opacity-50"
                                disabled={disabled || submitting}
                                type="button"
                                onClick={handleClear}
                            >
                                <ComposerClearIcon className="size-3.5" />
                            </button>
                        ) : null}
                        </div>
                        </div>
                    </div>
                </div>
                <div className="activity-composer__thread-controls flex min-h-[28px] shrink-0 items-end gap-2">
                    {!editing ? footerTools : null}
                    {editing ? (
                        <Button
                            aria-label="取消编辑"
                            className="!h-[28px] !min-h-[28px] !w-[28px] !min-w-[28px] shrink-0 !rounded-[99px] !p-0"
                            disabled={disabled || submitting}
                            size="xs"
                            type="secondary"
                            onClick={onCancel}
                        >
                            <ComposerCancelIcon className="size-4" />
                        </Button>
                    ) : null}
                    {/* 回复框清空在发送按钮左侧，编辑态清空在输入框内部。 */}
                    {!editing && hasDraft ? (
                        <button
                            aria-label="清空内容"
                            className="activity-composer__clear activity-composer__clear--thread"
                            disabled={disabled || submitting}
                            type="button"
                            onClick={handleClear}
                        >
                            <ComposerClearIcon className="size-3.5" />
                        </button>
                    ) : null}
                    {sendModeMenu}
                    <Button
                        aria-label={editing ? '保存编辑' : '发布回复'}
                        className="!h-[28px] !min-h-[28px] !w-[28px] !min-w-[28px] shrink-0 !rounded-[99px] !p-0"
                        disabled={disabled || submitting || uploadingAttachments.length > 0 || !payload.canSubmit}
                        loading={submitting}
                        size="xxs"
                        type="primary"
                        onClick={() => void handleSubmit()}
                    >
                        <ThreadSendIcon className="size-4" />
                    </Button>
                </div>
            </div>
        );
    }

    return (
        <div className={['activity-composer flex flex-col gap-2', flush ? 'pb-2' : 'border-t [border-top-style:solid] border-[var(--color-line-border-subtle,var(--app-border))] pb-2 pt-4', className].filter(Boolean).join(' ')}>
            {showAttachmentList ? <AttachmentCards attachments={fileAttachments} existingAttachments={retainedAttachments} uploadingAttachments={uploadingAttachments} onCancelUpload={cancelUploadingAttachment} onRemove={removeFileAttachment} onRemoveExisting={removeExistingAttachment} /> : null}
            <div className="flex items-start gap-2">
                {hasCustomPresentation && !hideAvatar ? (
                    <Avatar
                        autoContrast
                        name={currentUser?.name ?? '当前用户'}
                        rounded
                        size={36}
                        src={currentUser?.avatarUrl}
                    />
                ) : null}
                <div className={`flex min-w-0 flex-1 flex-col ${syncOption ? 'gap-1' : 'gap-3'}`}>
                    {/* Figma 4431-153086 / 5597-1038：编辑器、字数与发送按钮共处一个描边框，聚焦时描边转深 */}
                    <div
                        ref={composerBoxRef}
                        className={['activity-composer__box', !disabled && !submitting ? 'cursor-text' : null, hasDraft ? 'activity-composer__box--active' : null, editorLeading ? 'flex flex-col gap-3' : null, editorLeading ? editorGapClassName : null].filter(Boolean).join(' ')}
                        onClick={handleBoxClick}
                    >
                        {editorLeading ? <div className="activity-composer__leading">{editorLeading}</div> : null}
                        <div className="activity-composer__input-row">
                            <ActivityRichTextEditor
                                abeeMentionDisabled={abeeMentionDisabled}
                            abeeMentionEnabled={abeeMentionEnabled}
                                className="activity-editor--composer min-w-0 flex-1"
                                disabled={disabled || submitting}
                                maxCharacters={maxCharacters}
                                fetchMentions={fetchMentions}
                                key={`main-${editorNonce}`}
                                objectId={objectId}
                                objectType={objectType}
                                placeholder={placeholder}
                                sendMode={editing ? 'mod-enter' : sendMode}
                                showCounter={false}
                                value={value ?? restoredDraft?.content}
                                onChange={handlePayloadChange}
                                onFileAttachmentsChange={setFileAttachments}
                                onAttachmentUploadsChange={setUploadingAttachments}
                                onEditorReady={(editor) => {
                                    editorRef.current = editor;
                                    // 正文靠 value 注入，附件得写进编辑器内部，否则下一次 emit 会把它抹掉
                                    const draftAttachments = restoredDraft?.attachments ?? [];
                                    if (restoredAttachmentsRef.current || draftAttachments.length === 0) return;
                                    restoredAttachmentsRef.current = true;
                                    editor.restoreFileAttachments(draftAttachments.map((item) => ({
                                        storageObjectId: item.storageObjectId,
                                        fileName: item.fileName,
                                        fileSize: item.fileSize,
                                        contentType: item.contentType,
                                    })));
                                }}
                                onSubmit={() => void handleSubmit()}
                            />
                            {hasDraft ? (
                                <button
                                    aria-label="清空内容"
                                    className="activity-composer__clear"
                                    disabled={disabled || submitting}
                                    type="button"
                                    onClick={handleClear}
                                >
                                    <ComposerClearIcon className="size-3.5" />
                                </button>
                            ) : null}
                        </div>
                        <div className={['activity-composer__footer', compactFooter ? '!min-h-8' : null, footerClassName].filter(Boolean).join(' ')} data-node-id="2542:70289">
                            {footerTools}
                            <div className={`activity-composer__actions flex shrink-0 items-center gap-2${toolbarLeading ? ' activity-composer__actions--with-toolbar' : ''}`}>
                                {toolbarLeading}
                                {editing ? <Button disabled={disabled || submitting} type="secondary" onClick={onCancel}>取消</Button> : null}
                                {sendModeMenu}
                                {iconOnlySubmit || !hasCustomPresentation ? (
                                    <Tooltip label={iconOnlySubmit ? '发布动态' : editing ? '保存' : '评论'}>
                                        <button
                                            aria-label={iconOnlySubmit ? '发布动态' : editing ? '保存' : '评论'}
                                            className="activity-composer__send"
                                            disabled={disabled || submitting || uploadingAttachments.length > 0 || !payload.canSubmit}
                                            type="button"
                                            onClick={() => void handleSubmit()}
                                        >
                                            {submitting ? <InlineLoading /> : <ComposerSendIcon className="size-4" />}
                                        </button>
                                    </Tooltip>
                                ) : (
                                    <Button
                                        className="!h-10 !gap-1.5 !rounded-[99px] !px-5"
                                        disabled={disabled || submitting || uploadingAttachments.length > 0 || !payload.canSubmit}
                                        leftSection={<CommentPlaneIcon className="size-5" />}
                                        loading={submitting}
                                        size="md"
                                        type="primary"
                                        onClick={() => void handleSubmit()}
                                    >
                                        {editing ? '保存' : '评论'}
                                    </Button>
                                )}
                            </div>
                        </div>
                    </div>
                    {syncOption}
                </div>
            </div>
        </div>
    );
}

function AttachmentCards({
    existingAttachments,
    attachments,
    uploadingAttachments,
    onCancelUpload,
    onRemove,
    onRemoveExisting,
}: {
    existingAttachments: ActivityAttachment[];
    attachments: ActivityAttachmentInput[];
    uploadingAttachments: ActivityUploadingAttachment[];
    onCancelUpload: (attachment: ActivityUploadingAttachment) => void;
    onRemove: (storageObjectId: string) => void;
    onRemoveExisting: (attachmentId: string) => void;
}) {
    return (
        <div aria-label="已添加附件" className="activity-composer__attachments">
            {existingAttachments.map((attachment) => (
                <div className="activity-composer__attachment-card" key={attachment.id}>
                    <Paperclip aria-hidden className="activity-composer__attachment-icon" size={16} stroke={1.7} />
                    <span className="activity-composer__attachment-name" title={attachment.fileName}>{attachment.fileName}</span>
                    <button aria-label={`移除附件 ${attachment.fileName}`} className="activity-composer__attachment-remove" type="button" onClick={() => onRemoveExisting(attachment.id)}>
                        <AttachmentCloseIcon />
                    </button>
                </div>
            ))}
            {uploadingAttachments.map((attachment) => (
                <div aria-busy="true" aria-label={`附件上传中 ${attachment.fileName}`} className="activity-composer__attachment-card activity-composer__attachment-card--uploading" key={attachment.id} title={attachment.fileName}>
                    {/* Figma 6156-1324：上传中只给转圈和「上传中」，文件名传完才出现 */}
                    <span className="activity-composer__attachment-uploading">
                        <AttachmentUploadingIcon className="activity-composer__attachment-spinner" />
                        <span className="activity-composer__attachment-status">上传中</span>
                    </span>
                    <button aria-label={`取消上传附件 ${attachment.fileName}`} className="activity-composer__attachment-remove" type="button" onClick={() => onCancelUpload(attachment)}>
                        <AttachmentCloseIcon />
                    </button>
                </div>
            ))}
            {attachments.map((attachment) => (
                <div className="activity-composer__attachment-card" key={attachment.storageObjectId}>
                    <Paperclip aria-hidden className="activity-composer__attachment-icon" size={16} stroke={1.7} />
                    <span className="activity-composer__attachment-name" title={attachment.fileName}>{attachment.fileName}</span>
                    <button aria-label={`移除附件 ${attachment.fileName}`} className="activity-composer__attachment-remove" type="button" onClick={() => onRemove(attachment.storageObjectId)}>
                        <AttachmentCloseIcon />
                    </button>
                </div>
            ))}
        </div>
    );
}
