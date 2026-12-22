import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ChangeEvent, type ClipboardEvent, type CSSProperties, type DragEvent, type KeyboardEvent, type RefObject } from 'react';
import type { Editor } from '@domternal/core';
import { imageUploadPluginKey } from '@domternal/extension-image';
import {
    DomternalBubbleMenu,
    DomternalNotionColorPicker,
    useEditor,
    useEditorState,
} from '@domternal/react';
import { Select, showNotification } from '@gate/gate-ui';
import { ACTIVITY_COMMENT_CONTENT_MAX_LENGTH, type ActivityAttachmentInput, type ActivityMentionUser, type ActivityObjectType } from '@/api/activityApi';
import { PROJECT_MATERIAL_MAX_UPLOAD_BYTES, PROJECT_MATERIAL_MAX_UPLOAD_SIZE_LABEL, uploadActivityAttachment } from '@/api/projectMaterialsApi';
import { createActivityEditorExtensions, defaultPlaceholder } from './activityEditorExtensions';
import { ACTIVITY_SLASH_PLUGIN_KEY } from './activitySlashCommand';
import { activityMentionSuggestionPluginKey } from './activityMentionSuggestion';
import type { ActivitySendMode } from './activitySendMode';
import { hydrateActivityMentions } from './activityEditorMentions';
import { hydrateActivityColors } from './activityEditorColors';
import {
    collectActivityMediaURLs,
    createActivityEditorPayload,
    getActivityEditorMarkdown,
    getActivityEditorPlainTextLength,
    getEditorAttachments,
    getEditorMediaAttachments,
    isActivityImageUpload,
    type ActivityEditorPayload,
} from './activityEditorPayload';
import { localizeActivityEditorControls } from './activityTableView';
import { extractFilesFromClipboard } from '@/utils/extractFilesFromClipboard';
import '@domternal/theme';
import './activityEditor.css';
import '@/components/markdown/markdownTypography.css';

export type ActivityUploadingAttachment = {
    id: string;
    fileName: string;
    cancelUpload: () => void;
};

export type ActivityEditorHandle = {
    focus: () => void;
    clearContent: () => void;
    openAttachmentPicker: () => void;
    removeFileAttachment: (storageObjectId: string) => void;
    /** 恢复本地草稿里的附件；正文走 value，附件必须写进编辑器内部才不会被下一次 emit 抹掉 */
    restoreFileAttachments: (attachments: ActivityAttachmentInput[]) => void;
};


const ACTIVITY_ATTACHMENT_MAX_COUNT = 5;
const ACTIVITY_INLINE_MEDIA_UPLOAD_CATEGORY = 'activity-inline-media';
const CODE_LANGUAGE_OPTIONS = [
    { value: 'text', label: '纯文本' },
    { value: 'javascript', label: 'JavaScript' },
    { value: 'typescript', label: 'TypeScript' },
    { value: 'jsx', label: 'JSX' },
    { value: 'tsx', label: 'TSX' },
    { value: 'html', label: 'HTML' },
    { value: 'css', label: 'CSS' },
    { value: 'scss', label: 'SCSS' },
    { value: 'json', label: 'JSON' },
    { value: 'yaml', label: 'YAML' },
    { value: 'markdown', label: 'Markdown' },
    { value: 'bash', label: 'Bash' },
    { value: 'python', label: 'Python' },
    { value: 'java', label: 'Java' },
    { value: 'go', label: 'Go' },
    { value: 'rust', label: 'Rust' },
    { value: 'c', label: 'C' },
    { value: 'cpp', label: 'C++' },
    { value: 'csharp', label: 'C#' },
    { value: 'sql', label: 'SQL' },
    { value: 'dockerfile', label: 'Dockerfile' },
];

function getActiveCodeBlock(editor: Editor) {
    const { $from } = editor.state.selection;
    for (let depth = $from.depth; depth > 0; depth -= 1) {
        const node = $from.node(depth);
        if (node.type.name !== 'codeBlock') continue;
        const language = typeof node.attrs.language === 'string' && node.attrs.language
            ? node.attrs.language
            : 'text';
        return { language, pos: $from.before(depth) };
    }
    return null;
}

/** 与后端 ImageBed / project material 允许列表对齐的扩展名。 */
const ACTIVITY_ATTACHMENT_ALLOWED_EXTENSIONS = new Set([
    '.jpg', '.jpeg', '.png', '.gif', '.webp', '.bmp', '.tiff', '.tif', '.svg',
    '.pdf',
    '.txt', '.md', '.csv',
    '.doc', '.docx',
    '.xls', '.xlsx',
    '.ppt', '.pptx',
    '.mp4', '.webm', '.mov', '.avi', '.mkv',
]);

const ACTIVITY_ATTACHMENT_SUPPORTED_TYPES_HINT =
    '图片、PDF、Word（.doc/.docx）、Excel（.xls/.xlsx）、PowerPoint（.ppt/.pptx）、纯文本（.txt/.md/.csv）和常见视频';

function activityAttachmentExtension(fileName: string) {
    const trimmed = fileName.trim();
    const dot = trimmed.lastIndexOf('.');
    if (dot < 0) return '';
    return trimmed.slice(dot).toLowerCase();
}

function isActivityAttachmentFileAllowed(file: File) {
    const ext = activityAttachmentExtension(file.name);
    if (ext && ACTIVITY_ATTACHMENT_ALLOWED_EXTENSIONS.has(ext)) return true;
    const type = (file.type || '').toLowerCase();
    if (!type) return false;
    return type.startsWith('image/')
        || type.startsWith('video/')
        || type === 'application/pdf'
        || type === 'text/plain'
        || type === 'text/markdown'
        || type === 'text/csv'
        || type === 'application/msword'
        || type === 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
        || type === 'application/vnd.ms-excel'
        || type === 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
        || type === 'application/vnd.ms-powerpoint'
        || type === 'application/vnd.openxmlformats-officedocument.presentationml.presentation';
}

/** 对齐 Abee 口吻：先列支持类型，再点名当前文件暂不支持。 */
export function buildActivityUploadFileTypeNotAllowedMessage(fileName: string) {
    const name = fileName.trim() || '该文件';
    return `附件仅支持${ACTIVITY_ATTACHMENT_SUPPORTED_TYPES_HINT}，${name} 暂不支持`;
}

function buildActivityUploadFileTooLargeMessage(fileName: string) {
    return `「${fileName || '文件'}」超过 ${PROJECT_MATERIAL_MAX_UPLOAD_SIZE_LABEL}，请重新上传`;
}

function filterOversizedActivityUploadFiles(files: File[]) {
    const oversizedFiles = files.filter((file) => file.size > PROJECT_MATERIAL_MAX_UPLOAD_BYTES);
    if (oversizedFiles.length > 0) {
        const firstFileName = oversizedFiles[0]?.name || '文件';
        const message = oversizedFiles.length === 1
            ? buildActivityUploadFileTooLargeMessage(firstFileName)
            : `「${firstFileName}」等 ${oversizedFiles.length} 个文件超过 ${PROJECT_MATERIAL_MAX_UPLOAD_SIZE_LABEL}，请重新上传`;
        showNotification({ type: 'error', message });
    }
    return files.filter((file) => file.size <= PROJECT_MATERIAL_MAX_UPLOAD_BYTES);
}

function filterDisallowedActivityUploadFiles(files: File[]) {
    const disallowed = files.filter((file) => !isActivityAttachmentFileAllowed(file));
    if (disallowed.length === 1) {
        showNotification({
            type: 'error',
            message: buildActivityUploadFileTypeNotAllowedMessage(disallowed[0]?.name || '文件'),
        });
    } else if (disallowed.length > 1) {
        const firstName = disallowed[0]?.name || '文件';
        showNotification({
            type: 'error',
            message: `附件仅支持${ACTIVITY_ATTACHMENT_SUPPORTED_TYPES_HINT}，${firstName} 等 ${disallowed.length} 个文件暂不支持`,
        });
    }
    return files.filter((file) => isActivityAttachmentFileAllowed(file));
}
const ACTIVITY_ATTACHMENT_ACCEPT = [
    '.jpg',
    '.jpeg',
    '.png',
    '.gif',
    '.webp',
    '.bmp',
    '.tiff',
    '.tif',
    '.svg',
    '.pdf',
    '.txt',
    '.md',
    '.csv',
    '.doc',
    '.docx',
    '.xls',
    '.xlsx',
    '.ppt',
    '.pptx',
    '.mp4',
    '.webm',
    '.mov',
    '.avi',
    '.mkv',
    'image/jpeg',
    'image/png',
    'image/gif',
    'image/webp',
    'image/bmp',
    'image/tiff',
    'image/svg+xml',
    'application/pdf',
    'text/plain',
    'text/markdown',
    'text/csv',
    'application/msword',
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    'application/vnd.ms-excel',
    'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    'application/vnd.ms-powerpoint',
    'application/vnd.openxmlformats-officedocument.presentationml.presentation',
    'video/mp4',
    'video/webm',
    'video/quicktime',
    'video/x-msvideo',
    'video/x-matroska',
].join(',');

type ActivityUploadTarget = 'attachment' | 'media';


type MediaUploadResult = {
    placeholderId: string;
    url: string;
    fileName: string;
};

type MediaUploadReplaceRange = {
    from: number;
    to: number;
};

type MediaUploadDecorations = {
    find: (
        from?: number,
        to?: number,
        predicate?: (spec: Record<string, unknown>) => boolean,
    ) => Array<{ from: number }>;
};
const MEDIA_UPLOAD_PLACEHOLDER_ROW_CLASS = 'activity-editor__media-upload-placeholder-row';


function findMediaUploadPlaceholderPosition(editor: Editor, placeholderId: string) {
    const decorations = imageUploadPluginKey.getState(editor.state) as MediaUploadDecorations | undefined;
    return decorations?.find(undefined, undefined, (spec) => spec.id === placeholderId)[0]?.from;
}

function getEmptyTextBlockReplaceRange(editor: Editor): MediaUploadReplaceRange | undefined {
    const { selection } = editor.state;
    if (!selection.empty) return undefined;
    const { $from } = selection;
    if ($from.depth === 0 || !$from.parent.isTextblock || $from.parent.content.size > 0) return undefined;
    return {
        from: $from.before($from.depth),
        to: $from.after($from.depth),
    };
}

function syncMediaUploadPlaceholderRows(editor: Editor) {
    const rows = Array.from(editor.view.dom.querySelectorAll<HTMLElement>(`.${MEDIA_UPLOAD_PLACEHOLDER_ROW_CLASS}`));
    rows.forEach((row) => {
        if (!row.querySelector('.domternal-image-uploading')) {
            row.classList.remove(MEDIA_UPLOAD_PLACEHOLDER_ROW_CLASS);
        }
    });
}

function styleMediaUploadPlaceholders(editor: Editor) {
    const placeholders = Array.from(editor.view.dom.querySelectorAll<HTMLElement>('.domternal-image-uploading'));
    placeholders.forEach((placeholder, index) => {
        const followsMediaNode = placeholder.previousElementSibling?.classList.contains('dm-image-resizable') ?? false;
        placeholder.dataset.activityMediaUpload = 'true';
        placeholder.setAttribute('aria-busy', 'true');
        placeholder.setAttribute('aria-label', '媒体上传中');
        placeholder.classList.add('dm-image-resizable');
        const mediaRow = placeholder.closest('p');
        if (mediaRow && mediaRow.textContent.trim().length === 0) {
            mediaRow.classList.add(MEDIA_UPLOAD_PLACEHOLDER_ROW_CLASS);
        }
        placeholder.style.width = '150px';
        placeholder.style.display = 'inline-block';
        placeholder.style.height = '150px';
        placeholder.style.lineHeight = '0';
        placeholder.style.verticalAlign = 'baseline';
        placeholder.style.borderWidth = '1px';
        placeholder.style.borderStyle = 'dashed';
        placeholder.style.borderColor = 'var(--color-line-border-strong, var(--app-border, #e4e7ec))';
        placeholder.style.boxShadow = 'inset 0 0 0 1px color-mix(in srgb, var(--color-line-border-subtle, var(--app-border, #e4e7ec)) 72%, transparent)';
        placeholder.style.marginLeft = followsMediaNode || index > 0 ? '4px' : '0';
        placeholder.style.marginRight = '0';
    });
    syncMediaUploadPlaceholderRows(editor);
}

function addMediaUploadPlaceholder(editor: Editor, placeholderId: string) {
    const pos = editor.state.selection.from;
    editor.view.dispatch(editor.state.tr.setMeta(imageUploadPluginKey, {
        type: 'add',
        id: placeholderId,
        pos,
    }));
    styleMediaUploadPlaceholders(editor);
}

function removeMediaUploadPlaceholder(editor: Editor, placeholderId: string) {
    editor.view.dispatch(editor.state.tr.setMeta(imageUploadPluginKey, {
        type: 'remove',
        id: placeholderId,
    }));
    syncMediaUploadPlaceholderRows(editor);
}

function replaceMediaUploadPlaceholders(editor: Editor, uploads: MediaUploadResult[], replaceRange?: MediaUploadReplaceRange) {
    const imageType = editor.state.schema.nodes.image;
    if (!imageType || uploads.length === 0) return false;

    const positionedUploads = uploads
        .map((upload, index) => ({
            ...upload,
            index,
            position: findMediaUploadPlaceholderPosition(editor, upload.placeholderId),
        }))
        .filter((upload): upload is MediaUploadResult & { index: number; position: number } => upload.position !== undefined);
    if (positionedUploads.length === 0) return false;

    if (replaceRange) {
        const imageNodes = positionedUploads
            .sort((left, right) => left.index - right.index)
            .map((upload) => imageType.create({
                src: upload.url,
                alt: upload.fileName,
            }));
        editor.view.dispatch(editor.state.tr.replaceWith(replaceRange.from, replaceRange.to, imageNodes));
        return true;
    }

    let transaction = editor.state.tr;
    for (const upload of positionedUploads.sort((left, right) => right.position - left.position || right.index - left.index)) {
        transaction = transaction.insert(transaction.mapping.map(upload.position, -1), imageType.create({
            src: upload.url,
            alt: upload.fileName,
        }));
    }
    editor.view.dispatch(transaction);
    return true;
}

export type ActivityRichTextEditorProps = {
    objectType?: ActivityObjectType;
    objectId?: string;
    value?: string;
    placeholder?: string;
    maxCharacters?: number;
    disabled?: boolean;
    autoFocus?: boolean;
    compact?: boolean;
    hideEmptyCounter?: boolean;
    /** 关掉编辑器自带的右下角字数，改由外层在输入框底行渲染（Figma 4431-153086 把它挪到了左下）。 */
    showCounter?: boolean;
    className?: string;
    fetchMentions?: (query: string) => Promise<ActivityMentionUser[]>;
    /** Abee 思考/流式期间置灰 @ 列表中的 Abee。 */
    abeeMentionDisabled?: boolean;
    /** Embedded readers without the Abee chat bridge can hide the virtual mention. */
    abeeMentionEnabled?: boolean;
    onChange?: (payload: ActivityEditorPayload) => void;
    onFileAttachmentsChange?: (attachments: ActivityAttachmentInput[]) => void;
    onAttachmentUploadsChange?: (attachments: ActivityUploadingAttachment[]) => void;
    onEditorReady?: (editor: ActivityEditorHandle) => void;
    /** Standalone and edit composers keep modifier Enter unless explicitly configured. */
    sendMode?: ActivitySendMode;
    onSubmit?: () => void;
};

const emptyMentionFetcher = async () => [] as ActivityMentionUser[];

function dataTransferContainsFiles(dataTransfer: DataTransfer | null) {
    if (!dataTransfer) return false;
    if (dataTransfer.files.length > 0) return true;
    return Array.from(dataTransfer.types).includes('Files');
}

function clipboardDataContainsText(clipboardData: DataTransfer | null) {
    if (!clipboardData) return false;
    if (!Array.from(clipboardData.types).includes('text/plain')) return false;
    return clipboardData.getData('text/plain').length > 0;
}




/** Notion-style Domternal editor for Moments comments, topics, and replies. */
export function ActivityRichTextEditor({
    objectType,
    objectId,
    value = '',
    placeholder = defaultPlaceholder,
    maxCharacters = ACTIVITY_COMMENT_CONTENT_MAX_LENGTH,
    disabled = false,
    autoFocus = false,
    compact = false,
    hideEmptyCounter = false,
    showCounter = true,
    className,
    fetchMentions = emptyMentionFetcher,
    abeeMentionDisabled = false,
    abeeMentionEnabled = true,
    onChange,
    onFileAttachmentsChange,
    onAttachmentUploadsChange,
    onEditorReady,
    sendMode = 'mod-enter',
    onSubmit,
}: ActivityRichTextEditorProps) {
    const attachmentInputRef = useRef<HTMLInputElement>(null);
    const mediaInputRef = useRef<HTMLInputElement>(null);
    const rootRef = useRef<HTMLDivElement>(null);
    const externalValueRef = useRef<string | undefined>();
    const attachmentsRef = useRef<ActivityAttachmentInput[]>([]);
    const attachmentCountRef = useRef(0);
    const pendingUploadCountRef = useRef(0);
    const uploadedByUrlRef = useRef(new Map<string, ActivityAttachmentInput>());
    const uploadingAttachmentsRef = useRef<ActivityUploadingAttachment[]>([]);
    const uploadSequenceRef = useRef(0);
    const mediaUploadControllersRef = useRef(new Map<string, AbortController>());
    const fetchMentionsRef = useRef(fetchMentions);
    const onChangeRef = useRef(onChange);
    const uploadFileRef = useRef<(file: File, options?: { signal?: AbortSignal; target?: ActivityUploadTarget; trackAsAttachment?: boolean }) => Promise<{ url: string; attachment: ActivityAttachmentInput }>>();
    const [uploadCount, setUploadCount] = useState(0);
    const canUploadAttachments = Boolean(objectType && objectId);

    fetchMentionsRef.current = fetchMentions;
    onChangeRef.current = onChange;
    const updateUploadingAttachments = useCallback((updater: (items: ActivityUploadingAttachment[]) => ActivityUploadingAttachment[]) => {
        const nextItems = updater(uploadingAttachmentsRef.current);
        uploadingAttachmentsRef.current = nextItems;
        onAttachmentUploadsChange?.(nextItems);
    }, [onAttachmentUploadsChange]);


    const uploadFile = useCallback(async (
        file: File,
        {
            signal,
            target = 'attachment',
        }: {
            signal?: AbortSignal;
            target?: ActivityUploadTarget;
        } = {},
    ) => {
        if (!objectType || !objectId) {
            throw new Error('动态对象未就绪，无法上传附件');
        }
        if (file.size > PROJECT_MATERIAL_MAX_UPLOAD_BYTES) {
            const error = new Error(buildActivityUploadFileTooLargeMessage(file.name));
            showNotification({ type: 'error', message: error.message });
            throw error;
        }
        if (!isActivityAttachmentFileAllowed(file)) {
            const error = new Error(buildActivityUploadFileTypeNotAllowedMessage(file.name));
            showNotification({ type: 'error', message: error.message });
            throw error;
        }
        if (attachmentCountRef.current + pendingUploadCountRef.current >= ACTIVITY_ATTACHMENT_MAX_COUNT) {
            const error = new Error(`最多上传 ${ACTIVITY_ATTACHMENT_MAX_COUNT} 个附件`);
            showNotification({ type: 'error', message: error.message });
            throw error;
        }
        pendingUploadCountRef.current += 1;
        setUploadCount((count) => count + 1);
        try {
            const uploaded = await uploadActivityAttachment(file, {
                category: target === 'media' ? ACTIVITY_INLINE_MEDIA_UPLOAD_CATEGORY : undefined,
                entityType: objectType,
                entityId: objectId,
                signal,
            });
            const attachment: ActivityAttachmentInput = {
                storageObjectId: uploaded.storage_object_id,
                fileName: uploaded.file_name,
                fileSize: uploaded.size_bytes,
                contentType: uploaded.content_type,
                localFile: file,
                ...(uploaded.url ? { downloadUrl: uploaded.url, sourceUrl: uploaded.url } : {}),
            };
            if (uploaded.url) uploadedByUrlRef.current.set(uploaded.url, attachment);
            return { url: uploaded.url, attachment };
        } finally {
            pendingUploadCountRef.current = Math.max(0, pendingUploadCountRef.current - 1);
            setUploadCount((count) => Math.max(0, count - 1));
        }
    }, [objectId, objectType]);
    uploadFileRef.current = uploadFile;

    const extensions = useMemo(() => createActivityEditorExtensions({
        placeholder,
        maxCharacters,
        canUploadAttachments,
        abeeMentionDisabled,
        abeeMentionEnabled: abeeMentionEnabled && objectType !== 'feedback',
        fetchMentions: (query) => fetchMentionsRef.current(query),
        openAttachmentPicker: () => attachmentInputRef.current?.click(),
        openMediaPicker: () => mediaInputRef.current?.click(),
        uploadFile: canUploadAttachments ? (file) => {
            if (!uploadFileRef.current) throw new Error('动态对象未就绪，无法上传附件');
            return uploadFileRef.current(file, { target: 'media' });
        } : undefined,
    }), [abeeMentionDisabled, abeeMentionEnabled, canUploadAttachments, maxCharacters, objectType, placeholder]);
    const mergeAttachments = useCallback((current: Editor, fileAttachments = attachmentsRef.current) => {
        const fromDoc = getEditorAttachments(current, uploadedByUrlRef.current);
        const merged = new Map<string, ActivityAttachmentInput>();
        for (const item of [...fromDoc, ...fileAttachments]) {
            if (item.storageObjectId) merged.set(item.storageObjectId, item);
        }
        return [...merged.values()];
    }, []);
    const countEditorUploads = useCallback((current: Editor, fileAttachments = attachmentsRef.current) => (
        mergeAttachments(current, fileAttachments).length + collectActivityMediaURLs(current).length
    ), [mergeAttachments]);
    const emitPayload = useCallback((current: Editor, currentAttachments = attachmentsRef.current) => {
        const mergedAttachments = mergeAttachments(current, currentAttachments);
        const embeddedMediaCount = collectActivityMediaURLs(current).length;
        attachmentCountRef.current = mergedAttachments.length + embeddedMediaCount;
        const payload = createActivityEditorPayload(current, maxCharacters, mergedAttachments, embeddedMediaCount > 0);
        const limenMediaAttachments = getEditorMediaAttachments(current, uploadedByUrlRef.current);
        setPlainTextLength(payload.plainTextLength);
        onChangeRef.current?.({
            ...payload,
            limenMediaAttachments,
            canSubmit: payload.canSubmit && uploadCount === 0,
        });
    }, [maxCharacters, mergeAttachments, uploadCount]);

    const { editor, editorRef } = useEditor({
        extensions,
        immediatelyRender: false,
        editable: !disabled,
        autofocus: autoFocus ? 'end' : false,
        onUpdate: ({ editor: current }) => emitPayload(current),
    }, [canUploadAttachments, maxCharacters, placeholder]);

    const activeCodeBlockKey = useEditorState(editor, (current) => {
        const activeCodeBlock = getActiveCodeBlock(current);
        return activeCodeBlock ? `${activeCodeBlock.pos}\u0000${activeCodeBlock.language}` : '';
    });
    const [activeCodeBlockPosition, activeCodeBlockLanguage = 'text'] = activeCodeBlockKey?.split('\u0000') ?? [];
    const [codeLanguageControlStyle, setCodeLanguageControlStyle] = useState<CSSProperties | null>(null);

    useLayoutEffect(() => {
        if (!editor || !activeCodeBlockPosition || !rootRef.current) {
            setCodeLanguageControlStyle(null);
            return;
        }

        const frame = requestAnimationFrame(() => {
            const nodeDom = editor.view.nodeDOM(Number(activeCodeBlockPosition));
            const codeBlock = nodeDom instanceof HTMLElement
                ? (nodeDom.matches('pre') ? nodeDom : nodeDom.querySelector('pre'))
                : nodeDom?.parentElement?.closest('pre') ?? null;
            if (!(codeBlock instanceof HTMLElement) || !rootRef.current) {
                setCodeLanguageControlStyle(null);
                return;
            }

            const rootRect = rootRef.current.getBoundingClientRect();
            const codeBlockRect = codeBlock.getBoundingClientRect();
            setCodeLanguageControlStyle({
                right: rootRect.right - codeBlockRect.right + 8,
                top: codeBlockRect.top - rootRect.top + 8,
            });
        });

        return () => {
            cancelAnimationFrame(frame);
        };
    }, [activeCodeBlockPosition, editor]);

    const [plainTextLength, setPlainTextLength] = useState(() => (
        editor ? getActivityEditorPlainTextLength(editor) : 0
    ));

    const applyFormattingShortcut = useCallback((event: KeyboardEvent<HTMLDivElement>) => {
        if (!editor || disabled || event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229 || editor.view.composing) return;

        const mod = event.metaKey || event.ctrlKey;
        const run = (command: () => boolean) => {
            event.preventDefault();
            event.stopPropagation();
            command();
        };

        if (onSubmit && event.key === 'Enter' && !event.shiftKey && !event.altKey
            && (sendMode === 'enter' ? !mod : mod)
            && editor.view.dom.contains(event.target as Node)) {
            // Capture runs before ProseMirror: an open suggestion must get Enter first.
            if (ACTIVITY_SLASH_PLUGIN_KEY.getState(editor.state)?.active
                || activityMentionSuggestionPluginKey.getState(editor.state)?.active) return;
            event.preventDefault();
            event.stopPropagation();
            if (!event.repeat && uploadCount === 0 && pendingUploadCountRef.current === 0) onSubmit();
            return;
        }

        if (mod && event.altKey && !event.shiftKey) {
            if (event.code === 'Digit1') return run(() => editor.chain().focus().toggleHeading({ level: 1 }).run());
            if (event.code === 'Digit2') return run(() => editor.chain().focus().toggleHeading({ level: 2 }).run());
            if (event.code === 'Digit3') return run(() => editor.chain().focus().toggleHeading({ level: 3 }).run());
        }
        if (mod && event.shiftKey && !event.altKey) {
            if (event.code === 'Digit8') return run(() => editor.chain().focus().setParagraph().toggleBulletList().run());
            if (event.code === 'Digit9') return run(() => editor.chain().focus().setParagraph().toggleOrderedList().run());
            if (event.code === 'Digit7') return run(() => editor.chain().focus().setParagraph().toggleTaskList().run());
            if (event.code === 'Backslash') return run(() => editor.chain().focus().setParagraph().toggleCodeBlock().run());
            if (event.code === 'KeyU' && canUploadAttachments && uploadCount === 0) {
                event.preventDefault();
                event.stopPropagation();
                attachmentInputRef.current?.click();
            }
            return;
        }
        if (!mod && event.altKey && event.shiftKey && event.code === 'Period') {
            run(() => editor.chain().focus().setParagraph().toggleBlockquote().run());
        }
    }, [canUploadAttachments, disabled, editor, onSubmit, sendMode, uploadCount]);

    const ingestMediaFiles = useCallback(async (selectedFiles: File[]) => {
        if (!editor) return;
        const files = filterDisallowedActivityUploadFiles(filterOversizedActivityUploadFiles(selectedFiles));
        if (files.length === 0) return;
        const currentCount = countEditorUploads(editor);
        attachmentCountRef.current = currentCount;
        const remaining = ACTIVITY_ATTACHMENT_MAX_COUNT - currentCount - pendingUploadCountRef.current;
        if (remaining <= 0 || files.length > remaining) {
            showNotification({ type: 'error', message: `最多上传 ${ACTIVITY_ATTACHMENT_MAX_COUNT} 个附件` });
            return;
        }

        const replaceRange = getEmptyTextBlockReplaceRange(editor);
        const uploadingItems = files.map((file) => {
            uploadSequenceRef.current += 1;
            const controller = new AbortController();
            const placeholderId = `activity-media-upload-${Date.now()}-${uploadSequenceRef.current}`;
            mediaUploadControllersRef.current.set(placeholderId, controller);
            addMediaUploadPlaceholder(editor, placeholderId);
            return {
                placeholderId,
                fileName: file.name,
                file,
                controller,
            };
        });

        try {
            const uploadedFiles = (await Promise.all(uploadingItems.map(async (item) => {
                try {
                    const uploaded = await uploadFile(item.file, { signal: item.controller.signal, target: 'media' });
                    return {
                        placeholderId: item.placeholderId,
                        url: uploaded.url,
                        fileName: uploaded.attachment.fileName,
                    };
                } catch {
                    // Request layer surfaces non-cancel errors; canceled uploads are intentionally silent.
                    return null;
                }
            }))).filter((item): item is MediaUploadResult => item !== null && Boolean(item.url));
            if (replaceMediaUploadPlaceholders(editor, uploadedFiles, replaceRange)) {
                emitPayload(editor);
            }
            if (uploadedFiles.length > 0) {
                showNotification({ type: 'success', message: '上传成功' });
            }
        } finally {
            for (const item of uploadingItems) {
                mediaUploadControllersRef.current.delete(item.placeholderId);
                removeMediaUploadPlaceholder(editor, item.placeholderId);
            }
        }
    }, [countEditorUploads, editor, emitPayload, uploadFile]);

    const handleMediaSelection = useCallback(async (event: ChangeEvent<HTMLInputElement>) => {
        const selectedFiles = Array.from(event.currentTarget.files ?? []);
        event.currentTarget.value = '';
        if (!editor || selectedFiles.length === 0) return;
        await ingestMediaFiles(selectedFiles);
    }, [editor, ingestMediaFiles]);

    const ingestAttachmentFiles = useCallback(async (selectedFiles: File[]) => {
        if (!editor) return;
        const files = filterDisallowedActivityUploadFiles(filterOversizedActivityUploadFiles(selectedFiles));
        if (files.length === 0) return;
        const currentCount = countEditorUploads(editor);
        attachmentCountRef.current = currentCount;
        const remaining = ACTIVITY_ATTACHMENT_MAX_COUNT - currentCount - pendingUploadCountRef.current;
        if (remaining <= 0 || files.length > remaining) {
            showNotification({ type: 'error', message: `最多上传 ${ACTIVITY_ATTACHMENT_MAX_COUNT} 个附件` });
            return;
        }

        const uploadingItems = files.map((file) => {
            uploadSequenceRef.current += 1;
            const controller = new AbortController();
            return {
                id: `${Date.now()}-${uploadSequenceRef.current}`,
                fileName: file.name,
                file,
                controller,
                cancelUpload: () => controller.abort(),
            };
        });
        updateUploadingAttachments((items) => [...items, ...uploadingItems]);

        try {
            const uploadedFiles = (await Promise.all(uploadingItems.map(async (item) => {
                try {
                    const uploaded = await uploadFile(item.file, { signal: item.controller.signal, target: 'attachment' });
                    return { file: item.file, ...uploaded };
                } catch {
                    return null;
                }
            }))).flatMap((item) => (item ? [item] : []));
            const nextAttachments = [...attachmentsRef.current];
            for (const uploaded of uploadedFiles) {
                if (!nextAttachments.some((item) => item.storageObjectId === uploaded.attachment.storageObjectId)) {
                    nextAttachments.push(uploaded.attachment);
                }
            }
            attachmentsRef.current = nextAttachments;
            onFileAttachmentsChange?.(nextAttachments);
            emitPayload(editor, nextAttachments);
            if (uploadedFiles.length > 0) {
                showNotification({ type: 'success', message: '上传成功' });
            }
        } finally {
            const uploadingIds = new Set(uploadingItems.map((item) => item.id));
            updateUploadingAttachments((items) => items.filter((item) => !uploadingIds.has(item.id)));
        }
    }, [countEditorUploads, editor, emitPayload, onFileAttachmentsChange, updateUploadingAttachments, uploadFile]);

    const handleAttachmentSelection = useCallback(async (event: ChangeEvent<HTMLInputElement>) => {
        const selectedFiles = Array.from(event.currentTarget.files ?? []);
        event.currentTarget.value = '';
        if (!editor || selectedFiles.length === 0) return;
        await ingestAttachmentFiles(selectedFiles);
    }, [editor, ingestAttachmentFiles]);

    useEffect(() => {
        if (!editor) return;
        onEditorReady?.({
            focus: () => {
                if (editor.isEditable) editor.commands.focus();
            },
            clearContent: () => {
                for (const [placeholderId, controller] of mediaUploadControllersRef.current) {
                    controller.abort();
                    removeMediaUploadPlaceholder(editor, placeholderId);
                }
                mediaUploadControllersRef.current.clear();
                attachmentsRef.current = [];
                uploadedByUrlRef.current.clear();
                attachmentCountRef.current = 0;
                onFileAttachmentsChange?.([]);
                updateUploadingAttachments(() => []);
                // 清空后把光标留在开头并保持焦点：点「清空」不该让输入框失焦
                editor.chain().focus('start').clearContent().run();
                emitPayload(editor, []);
            },
            openAttachmentPicker: () => {
                attachmentInputRef.current?.click();
            },
            removeFileAttachment: (storageObjectId) => {
                const nextAttachments = attachmentsRef.current.filter((item) => item.storageObjectId !== storageObjectId);
                attachmentsRef.current = nextAttachments;
                attachmentCountRef.current = countEditorUploads(editor, nextAttachments);
                onFileAttachmentsChange?.(nextAttachments);
                emitPayload(editor, nextAttachments);
            },
            restoreFileAttachments: (attachments) => {
                attachmentsRef.current = attachments;
                attachmentCountRef.current = countEditorUploads(editor, attachments);
                onFileAttachmentsChange?.(attachments);
                emitPayload(editor, attachments);
            },
        });
    }, [countEditorUploads, editor, emitPayload, onEditorReady, onFileAttachmentsChange, updateUploadingAttachments]);

    useEffect(() => {
        const root = rootRef.current;
        if (!root || !editor) return;

        localizeActivityEditorControls(root);
        const observer = new MutationObserver((records) => {
            const targets = new Set<HTMLElement>([root]);
            for (const record of records) {
                if (record.target instanceof HTMLElement) targets.add(record.target);
                record.addedNodes.forEach((node) => {
                    if (node instanceof HTMLElement) targets.add(node);
                });
            }
            targets.forEach(localizeActivityEditorControls);
        });
        observer.observe(root, {
            attributes: true,
            attributeFilter: ['aria-label', 'title'],
            childList: true,
            subtree: true,
        });

        return () => observer.disconnect();
    }, [editor]);

    useEffect(() => {
        if (!editor) return;
        if (externalValueRef.current === value) return;
        externalValueRef.current = value;
        if (getActivityEditorMarkdown(editor) === value) return;
        editor.commands.setMarkdownContent(value || '');
        hydrateActivityMentions(editor);
        hydrateActivityColors(editor);
        setPlainTextLength(getActivityEditorPlainTextLength(editor));
    }, [editor, value]);

    useEffect(() => {
        if (editor) emitPayload(editor);
    }, [editor, emitPayload]);

    const suppressFileDragEvent = useCallback((event: DragEvent<HTMLDivElement>) => {
        if (!dataTransferContainsFiles(event.dataTransfer)) return;
        event.preventDefault();
        event.stopPropagation();
    }, []);

    const handlePasteCapture = useCallback((event: ClipboardEvent<HTMLDivElement>) => {
        if (!canUploadAttachments) {
            if (!clipboardDataContainsText(event.clipboardData)) {
                event.preventDefault();
                event.stopPropagation();
            }
            return;
        }
        const clipboardFiles = extractFilesFromClipboard(event.clipboardData);
        if (clipboardFiles.length === 0) return;
        event.preventDefault();
        event.stopPropagation();
        const imageFiles = clipboardFiles.filter((file) => isActivityImageUpload(file));
        const attachmentFiles = clipboardFiles.filter((file) => !isActivityImageUpload(file));
        if (imageFiles.length > 0) void ingestMediaFiles(imageFiles);
        if (attachmentFiles.length > 0) void ingestAttachmentFiles(attachmentFiles);
    }, [canUploadAttachments, ingestAttachmentFiles, ingestMediaFiles]);

    const exceeded = plainTextLength > maxCharacters;
    const rootClassName = [
        'activity-editor relative',
        compact ? 'activity-editor--compact bg-transparent text-[var(--color-text-text-primary,var(--app-text))]' : [
            'rounded-md border border-solid border-[var(--color-cmpt-input,var(--app-surface-alt))]',
            'bg-[var(--color-cmpt-input,var(--app-surface-alt))] text-[var(--color-text-text-primary,var(--app-text))]',
            'outline-none hover:border-[var(--color-cmpt-component-active,#303236)]',
            'focus-within:border-[var(--color-cmpt-component-active,#303236)]',
        ].join(' '),
        disabled && 'opacity-60',
        className,
    ].filter(Boolean).join(' ');

    return (
        <div
            ref={rootRef}
            className={rootClassName}
            onDragEnterCapture={suppressFileDragEvent}
            onDragOverCapture={suppressFileDragEvent}
            onDragStartCapture={(event) => {
                if (event.target instanceof HTMLElement && event.target.closest('.dm-image-resizable')) {
                    event.preventDefault();
                }
            }}
            onMouseDownCapture={(event) => {
                if (event.target instanceof HTMLElement && event.target.closest('.dm-image-resizable')) {
                    event.preventDefault();
                    event.stopPropagation();
                }
            }}
            onDropCapture={suppressFileDragEvent}
            onPasteCapture={handlePasteCapture}
            onKeyDownCapture={applyFormattingShortcut}
        >
            <div
                aria-label={placeholder}
                className="markdown-typography dm-editor dm-notion-mode"
                role="textbox"
            >
                <div ref={editorRef as RefObject<HTMLDivElement>} />
                {editor ? (
                    <>
                        <DomternalBubbleMenu
                            contexts={{
                                text: ['bold', 'italic', 'strike', '|', 'link'],
                                heading: ['bold', 'italic', 'strike', '|', 'link'],
                                image: null,
                                codeBlock: null,
                            }}
                            editor={editor}
                        />
                        <DomternalNotionColorPicker editor={editor} />
                    </>
                ) : null}
            </div>
            {editor && activeCodeBlockPosition && codeLanguageControlStyle ? (
                <div className="activity-code-language-control" contentEditable={false} style={codeLanguageControlStyle}>
                    <Select
                        allowDeselect={false}
                        aria-label="代码语言"
                        className="activity-code-language-select"
                        data={CODE_LANGUAGE_OPTIONS.some((option) => option.value === activeCodeBlockLanguage)
                            ? CODE_LANGUAGE_OPTIONS
                            : [{ value: activeCodeBlockLanguage, label: activeCodeBlockLanguage }, ...CODE_LANGUAGE_OPTIONS]}
                        dropdownSize="xs"
                        inlineSearchable
                        maxDropdownHeight={240}
                        popoverWidth={160}
                        value={activeCodeBlockLanguage}
                        onChange={(nextLanguage: string | null) => {
                            editor.chain().focus().updateAttributes('codeBlock', {
                                language: nextLanguage && nextLanguage !== 'text' ? nextLanguage : null,
                            }).run();
                        }}
                    />
                </div>
            ) : null}
            {canUploadAttachments ? (
                <>
                    <input
                        accept={ACTIVITY_ATTACHMENT_ACCEPT}
                        aria-label="添加附件"
                        className="hidden"
                        multiple
                        ref={attachmentInputRef}
                        type="file"
                        onChange={(event) => void handleAttachmentSelection(event)}
                    />
                    <input
                        accept="image/*"
                        aria-label="插入媒体"
                        className="hidden"
                        multiple
                        ref={mediaInputRef}
                        type="file"
                        onChange={(event) => void handleMediaSelection(event)}
                    />
                </>
            ) : null}
            {showCounter && !(hideEmptyCounter && plainTextLength === 0) ? (
                <div
                    data-activity-character-count
                    className={[
                        // compact（回复框/编辑态）对齐第一行文字，编辑态的 12px 内边距由 CSS 覆盖 top；主输入框仍贴底
                        `activity-editor__counter pointer-events-none absolute right-0 text-[12px] font-normal ${compact ? 'top-0 leading-[18px]' : 'bottom-0 leading-[28px]'}`,
                        exceeded ? 'text-[var(--function-error,var(--app-danger))]' : 'text-[var(--color-text-text-tertiary,#a0a3a7)]',
                    ].join(' ')}
                >
                    <output aria-live="polite">{plainTextLength}/{maxCharacters}</output>
                </div>
            ) : null}
        </div>
    );
}
