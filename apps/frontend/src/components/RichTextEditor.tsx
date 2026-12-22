import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState, type CSSProperties } from 'react';
import { Editor } from '@wangeditor/editor-for-react';
import {
    Boot,
    DomEditor,
    IDomEditor,
    IEditorConfig,
    SlateTransforms,
    SlateNode,
    SlateElement,
    SlateEditor,
} from '@wangeditor/editor';
import '@wangeditor/editor/dist/css/style.css';
import './RichTextEditor.css';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import { openPreviewModal, usePreviewModalStore } from '@/components/GlobalPreviewModal/store';
import { RICH_TEXT_OVERLAY_SELECTOR, sanitizeRichTextHtml } from './richTextHtml';
import { looksLikeMarkdown, markdownToEditorHtml } from './richTextMarkdownPaste';
import markdownModule from '@wangeditor/plugin-md';

import { orderedListMarkdownModule } from './wangEditorOrderedListMarkdown';
import { CompactRichTextToolbar } from './CompactRichTextToolbar';
import { RichTextEditorBoundary } from './RichTextEditorBoundary';
import { RichTextHtmlPreview } from './RichTextHtmlPreview';
import { normalizeRichTextEditorHtml } from './richTextEditorHtml';

/**
 * markdown 快捷输入：`# ` ~ `##### ` 转标题，`- ` / `+ ` / `* ` 转无序列表，
 * `1. ` 转有序列表（官方没有，见 wangEditorOrderedListMarkdown），`> ` 转引用，
 * `---` + 回车转分割线，```lang + 回车转代码块。
 *
 * 必须在任何编辑器实例创建之前注册，且只能注册一次——Boot 不做去重，
 * 重复注册会把 insertText / insertBreak 再包一层，输入一个空格会连着转换两次。
 * 模块级变量挡不住 HMR（改这个文件时模块会被重新执行），所以标记挂在 globalThis 上。
 */
const MARKDOWN_MODULE_FLAG = '__aicpWangEditorMarkdownRegistered__';
const bootScope = globalThis as Record<string, unknown>;
if (!bootScope[MARKDOWN_MODULE_FLAG]) {
    Boot.registerModule(markdownModule);
    // 补 `1. ` 有序列表：官方插件没有数字规则。排在它后面注册，于是包在最外层、
    // 先看到输入，不命中再原样交回官方那层。
    Boot.registerModule(orderedListMarkdownModule);
    bootScope[MARKDOWN_MODULE_FLAG] = true;
}

interface ImageLikeElement {
    type: 'image';
    src: string;
    [k: string]: unknown;
}

interface VideoLikeElement {
    type: 'video';
    src: string;
    [k: string]: unknown;
}

const isImageNode = (n: unknown): n is ImageLikeElement =>
    SlateElement.isElement(n as never) && (n as ImageLikeElement).type === 'image';

const isVideoNode = (n: unknown): n is VideoLikeElement =>
    SlateElement.isElement(n as never) && (n as VideoLikeElement).type === 'video';

/**
 * 在编辑器中查找 src === oldSrc 的 image 节点，并用 SlateTransforms 改 src。
 * 走 Slate 状态而非直接改 DOM 属性——Slate 重渲染会覆盖 DOM 属性。
 * 返回是否找到并替换。
 */
function replaceImageSrc(editor: IDomEditor, oldSrc: string, newSrc: string): boolean {
    let found = false;
    for (const [node, path] of SlateNode.descendants(editor)) {
        if (isImageNode(node) && node.src === oldSrc) {
            SlateTransforms.setNodes(
                editor,
                { src: newSrc } as unknown as Record<string, unknown>,
                { at: path, match: (n) => isImageNode(n) as unknown as boolean },
            );
            found = true;
        }
    }
    return found;
}

function replaceVideoSrc(editor: IDomEditor, oldSrc: string, newSrc: string): boolean {
    let found = false;
    for (const [node, path] of SlateNode.descendants(editor)) {
        if (isVideoNode(node) && node.src === oldSrc) {
            SlateTransforms.setNodes(
                editor,
                { src: newSrc } as unknown as Record<string, unknown>,
                { at: path, match: (n) => isVideoNode(n) as unknown as boolean },
            );
            found = true;
        }
    }
    return found;
}

/** Mount file input inside the editor so RightDrawer does not treat it as an outside click. */
function browseImagesInContainer(
    container: HTMLElement,
    upload: (file: File) => void,
) {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = 'image/*';
    input.multiple = true;
    input.style.display = 'none';
    container.appendChild(input);

    const removeInput = () => {
        input.remove();
        window.removeEventListener('focus', handleFocusReturn);
    };

    const handleFocusReturn = () => {
        window.setTimeout(removeInput, 0);
    };

    input.addEventListener('change', () => {
        const files = input.files;
        if (files) {
            for (const file of Array.from(files)) {
                upload(file);
            }
        }
        removeInput();
    }, { once: true });

    window.addEventListener('focus', handleFocusReturn, { once: true });
    input.click();
}

// 与浏览器内 `<video>` 预览能力对齐：AVI/MKV 即使能上传也无法稳定播放，故不在富文本内开放。
const VIDEO_ACCEPT_TYPES = ['video/mp4', 'video/webm', 'video/quicktime'] as const;
const VIDEO_ACCEPT = [...VIDEO_ACCEPT_TYPES, '.mp4', '.webm', '.mov'].join(',');

function isPlayableVideoFile(file: File): boolean {
    if (VIDEO_ACCEPT_TYPES.includes(file.type as typeof VIDEO_ACCEPT_TYPES[number])) return true;
    return /\.(mp4|webm|mov)$/i.test(file.name);
}

/** Keep the picker inside the drawer for the same reason as the image picker. */
function browseVideosInContainer(
    container: HTMLElement,
    upload: (file: File) => void,
) {
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = VIDEO_ACCEPT;
    input.multiple = true;
    input.style.display = 'none';
    container.appendChild(input);

    const removeInput = () => {
        input.remove();
        window.removeEventListener('focus', handleFocusReturn);
    };
    const handleFocusReturn = () => window.setTimeout(removeInput, 0);

    input.addEventListener('change', () => {
        for (const file of Array.from(input.files ?? [])) upload(file);
        removeInput();
    }, { once: true });
    window.addEventListener('focus', handleFocusReturn, { once: true });
    input.click();
}

export interface RichTextEditorHandle {
    /** Wait for uploads and read directly from Slate, never from a stale React draft. */
    getHtmlAfterUploads: () => Promise<string>;
}

interface MediaUpload {
    file: File;
    kind: 'image' | 'video';
    projectId: string | null | undefined;
    controller: AbortController;
    task: Promise<void> | null;
    error: boolean;
}

export interface RichTextEditorProps {
    value?: string;
    disabled?: boolean;
    onChange?: (html: string) => void;
    onBlur?: () => void;
    /** 失败退出不触发保存；调用方可结束自己的编辑会话。 */
    onCancel?: () => void;
    projectId?: string | null;
    imageUpload?: (file: File) => Promise<{ url: string }>;
    placeholder?: string;
    minHeight?: number;
    autoFocus?: boolean;
    showToolbar?: boolean;
    /** 是否允许点击编辑器内图片打开大图预览，默认开启。 */
    enableImagePreview?: boolean;
    /** 允许的工具列表；共享工具栏按可用宽度收纳溢出操作，不传时包含 todo / 表格。 */
    toolbarKeys?: string[];
}

const DEFAULT_TOOLBAR_KEYS: string[] = [
    'undo', 'redo', 'clearStyle',
    '|',
    'headerSelect', 'color', 'bgColor',
    '|',
    'bold', 'italic', 'underline', 'through',
    '|',
    'numberedList', 'bulletedList', 'todo',
    '|',
    'blockquote', 'divider', 'codeBlock', 'insertTable',
    '|',
    'uploadImage', 'uploadVideo', 'insertLink',
];

const DEFAULT_TABLE_HOVERBAR_KEYS = [
    'enter',
    'tableHeader',
    'tableFullWidth',
    'insertTableRow',
    'deleteTableRow',
    'insertTableCol',
    'deleteTableCol',
    'deleteTable',
];

const PANEL_SELECTOR = '.w-e-drop-panel, .w-e-select-list, .w-e-modal, .w-e-bar-item-menus-container';

/**
 * Focus landing on any of these floating layers still counts as staying in the editor.
 * 与各详情页的「点击外部保存」判定共用同一份清单，见 richTextHtml.ts。
 */
const RICH_TEXT_LAYER_SELECTOR = RICH_TEXT_OVERLAY_SELECTOR;

/** Pick uploadable media files out of a paste/drop event. */
function collectMediaFiles(dataTransfer: DataTransfer | null): File[] {
    if (!dataTransfer) return [];
    const out: File[] = [];
    for (const f of Array.from(dataTransfer.files ?? [])) {
        if (f.type.startsWith('image/') || isPlayableVideoFile(f)) out.push(f);
    }
    return out;
}

/** Escape an attribute value for safe interpolation into HTML attribute strings. */
function escapeHtmlAttr(s: string): string {
    return s
        .replace(/&/g, '&amp;')
        .replace(/"/g, '&quot;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;');
}

const RichTextEditorContent = forwardRef<RichTextEditorHandle, RichTextEditorProps & { onEditorError: () => void; uploads: Map<string, MediaUpload> }>(function RichTextEditorContent({ value, disabled = false, onChange, onBlur, projectId, imageUpload, placeholder = '', minHeight = 280, autoFocus = false, showToolbar = true, enableImagePreview = true, toolbarKeys, onEditorError, uploads }, ref) {
    const editorHtml = useMemo(() => normalizeRichTextEditorHtml(value), [value]);
    const [toolbarEditor, setToolbarEditor] = useState<IDomEditor | null>(null);
    const editorRef = useRef<IDomEditor | null>(null);
    const containerRef = useRef<HTMLDivElement>(null);
    const readyRef = useRef(false);
    // 记录最近一次 mousedown 是否落在编辑器容器内。点击容器内空白区域（工具栏间隙、
    // 文本区下方空白等不可聚焦位置）时，焦点会短暂离开 contenteditable，此时
    // relatedTarget 为 null，但点击仍在编辑器内，不应触发保存退出。
    const mousedownInsideRef = useRef(false);
    const imageUploadRef = useRef(imageUpload);
    imageUploadRef.current = imageUpload;
    const projectIdRef = useRef<string | null | undefined>(projectId);
    const pendingImagePreviewRef = useRef(false);
    const pendingUploadsRef = useRef(uploads);
    const disposedRef = useRef(false);
    const onChangeRef = useRef(onChange);
    onChangeRef.current = onChange;
    const [uploadVersion, setUploadVersion] = useState(0);
    const refreshUploads = () => {
        if (!disposedRef.current) setUploadVersion((version) => version + 1);
    };

    useEffect(() => { projectIdRef.current = projectId; }, [projectId]);
    useEffect(() => {
        if (disabled) toolbarEditor?.disable();
        else toolbarEditor?.enable();
    }, [disabled, toolbarEditor]);

    const forgetUpload = (url: string) => {
        const upload = pendingUploadsRef.current.get(url);
        if (!upload) return;
        upload.controller.abort();
        pendingUploadsRef.current.delete(url);
        URL.revokeObjectURL(url);
    };
    const pruneRemovedMedia = (editor: IDomEditor) => {
        const sources = new Set<string>();
        for (const [node] of SlateNode.descendants(editor)) {
            if (isImageNode(node) || isVideoNode(node)) sources.add(node.src);
        }
        let changed = false;
        for (const url of pendingUploadsRef.current.keys()) {
            if (!sources.has(url)) { forgetUpload(url); changed = true; }
        }
        if (changed) refreshUploads();
    };
    const publishHtml = (editor: IDomEditor) => {
        onChangeRef.current?.(editor.isEmpty() ? '' : editor.getHtml());
    };
    const protect = <T,>(operation: () => T): T | undefined => {
        try { return operation(); }
        catch { onEditorError(); return undefined; }
    };
    const runUpload = (editor: IDomEditor, url: string, upload: MediaUpload) => {
        upload.error = false;
        upload.controller = new AbortController();
        const controller = upload.controller;
        // 图片保留自定义上传扩展点；视频继续走项目物料接口。
        const customUpload = upload.kind === 'image' ? imageUploadRef.current : undefined;
        let request: Promise<{ url: string }>;
        try {
            request = customUpload
                ? customUpload(upload.file)
                : uploadProjectMaterial(upload.file, { projectId: upload.projectId, signal: upload.controller.signal });
        } catch {
            upload.error = true;
            refreshUploads();
            return;
        }
        upload.task = request
            .then((data) => {
                if (disposedRef.current || pendingUploadsRef.current.get(url) !== upload || upload.controller !== controller) return;
                protect(() => {
                    if (upload.kind === 'image') replaceImageSrc(editor, url, data.url);
                    else replaceVideoSrc(editor, url, data.url);
                    forgetUpload(url);
                    publishHtml(editor);
                });
            })
            .catch(() => {
                if (disposedRef.current || pendingUploadsRef.current.get(url) !== upload || upload.controller !== controller) return;
                // Keep the local preview and File for retry; do not silently delete user content.
                upload.error = true;
            })
            .finally(() => { if (upload.controller === controller) { upload.task = null; refreshUploads(); } });
        refreshUploads();
    };
    const insertImage = (editor: IDomEditor, file: File, insertFn?: (url: string, alt: string, href: string) => void) => {
        if (disposedRef.current) return;
        const url = URL.createObjectURL(file);
        const upload: MediaUpload = { file, kind: 'image', projectId: projectIdRef.current, controller: new AbortController(), task: null, error: false };
        pendingUploadsRef.current.set(url, upload);
        if (insertFn) insertFn(url, file.name, '');
        else editor.dangerouslyInsertHtml(`<p><img src="${url}" alt="${escapeHtmlAttr(file.name)}" /></p>`);
        runUpload(editor, url, upload);
    };
    const insertVideo = (editor: IDomEditor, file: File, insertFn?: (url: string, poster: string) => void) => {
        if (disposedRef.current) return;
        const url = URL.createObjectURL(file);
        const upload: MediaUpload = { file, kind: 'video', projectId: projectIdRef.current, controller: new AbortController(), task: null, error: false };
        pendingUploadsRef.current.set(url, upload);
        if (insertFn) insertFn(url, '');
        else editor.dangerouslyInsertHtml(`<p><video src="${url}" controls="controls"></video></p>`);
        runUpload(editor, url, upload);
    };

    useImperativeHandle(ref, () => ({
        async getHtmlAfterUploads() {
            const editor = editorRef.current;
            if (!editor || disposedRef.current) throw new Error('编辑器已关闭，请重新编辑');
            while (true) {
                if (disposedRef.current || editorRef.current !== editor) throw new Error('编辑器已关闭，请重新编辑');
                try { pruneRemovedMedia(editor); }
                catch { onEditorError(); throw new Error('编辑器异常，请重试后再保存'); }
                const tasks = [...pendingUploadsRef.current.values()].flatMap((upload) => upload.task ? [upload.task] : []);
                if (tasks.length === 0) break;
                await Promise.all(tasks);
            }
            if ([...pendingUploadsRef.current.values()].some((upload) => upload.error)) {
                throw new Error('媒体上传失败，请重试或移除失败媒体后保存');
            }
            let html: string;
            try { html = editor.isEmpty() ? '' : editor.getHtml(); }
            catch { onEditorError(); throw new Error('编辑器异常，请重试后再保存'); }
            const doc = new DOMParser().parseFromString(html, 'text/html');
            if (Array.from(doc.querySelectorAll('img, video')).some((media) => media.getAttribute('src')?.startsWith('blob:'))) {
                throw new Error('媒体尚未上传完成，请重新上传后保存');
            }
            return html;
        },
    }), []);

    useEffect(() => {
        if (!toolbarEditor) return;
        pruneRemovedMedia(toolbarEditor);
        for (const [url, upload] of pendingUploadsRef.current) {
            if (!upload.task) runUpload(toolbarEditor, url, upload);
        }
    }, [toolbarEditor]);

    // A browser reload/close must not silently discard pending or failed uploads.
    useEffect(() => {
        if (pendingUploadsRef.current.size === 0) return;
        const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
        window.addEventListener('beforeunload', warn);
        return () => window.removeEventListener('beforeunload', warn);
    }, [uploadVersion]);

    const editorConfig: Partial<IEditorConfig> = {
        readOnly: disabled,
        placeholder,
        // Disable every hover/selection toolbar — editing only via the main toolbar
        hoverbarKeys: {
            text:   { menuKeys: [] },
            link:   { menuKeys: [] },
            image:  { menuKeys: [] },
            pre:    { menuKeys: [] },
            table:  { menuKeys: DEFAULT_TABLE_HOVERBAR_KEYS },
            divider:{ menuKeys: [] },
            video:  { menuKeys: [] },
        },
        MENU_CONF: {
            uploadImage: {
                customUpload(file: File, insertFn: (url: string, alt: string, href: string) => void) {
                    const editor = editorRef.current;
                    if (editor) protect(() => insertImage(editor, file, insertFn));
                },
                // WangEditor 默认把 <input type="file"> 挂到 document.body，RightDrawer 会误判为外部点击而关闭。
                customBrowseAndUpload(insertFn: (url: string, alt: string, href: string) => void) {
                    const container = containerRef.current;
                    if (!container) return;
                    browseImagesInContainer(container, (file) => {
                        const editor = editorRef.current;
                        if (editor) protect(() => insertImage(editor, file, insertFn));
                    });
                },
            },
            uploadVideo: {
                allowedFileTypes: VIDEO_ACCEPT.split(','),
                customUpload(file: File, insertFn: (url: string, poster: string) => void) {
                    const editor = editorRef.current;
                    if (editor) protect(() => insertVideo(editor, file, insertFn));
                },
                customBrowseAndUpload(insertFn: (url: string, poster: string) => void) {
                    const container = containerRef.current;
                    if (!container) return;
                    browseVideosInContainer(container, (file) => {
                        const editor = editorRef.current;
                        if (editor) protect(() => insertVideo(editor, file, insertFn));
                    });
                },
            },
        },
        // 复制粘贴媒体：拦截 image/*、video/* 文件，先插入本地 blob 预览（秒显），上传成功后
        // 通过 SlateTransforms.setNodes 把 Slate 媒体节点的 src 改成 CDN URL（不是改 DOM 属性——
        // 直接改 DOM 会被 Slate 下次重渲染覆盖，导致 Enter 之后又回退到 blobUrl）。失败保留预览供重试。
        customPaste: (editor, event) => {
            try {
                const media = collectMediaFiles(event.clipboardData);
                if (media.length === 0) {
                    // 剪贴板里带 text/html（网页、飞书、Word）时，交给编辑器自己的 HTML 解析，
                    // 那已经是富文本了。只有纯文本来源（IDE、终端、.md 文件）才按 markdown 试转，
                    // 且要求命中块级语法——判据见 looksLikeMarkdown。
                    const pastedHtml = event.clipboardData?.getData('text/html') ?? '';
                    const pastedText = event.clipboardData?.getData('text/plain') ?? '';
                    if (pastedHtml) {
                        const normalized = normalizeRichTextEditorHtml(pastedHtml);
                        if (normalized !== pastedHtml) {
                            event.preventDefault();
                            editor.dangerouslyInsertHtml(sanitizeRichTextHtml(normalized));
                            return false;
                        }
                    }
                    if (!pastedHtml && looksLikeMarkdown(pastedText)) {
                        event.preventDefault();
                        editor.dangerouslyInsertHtml(
                            sanitizeRichTextHtml(markdownToEditorHtml(pastedText)),
                        );
                        return false;
                    }
                    // 非图片、非 markdown 的粘贴，走编辑器默认行为。
                    return true;
                }
                event.preventDefault();
                for (const file of media) {
                    if (isPlayableVideoFile(file)) insertVideo(editor, file);
                    else insertImage(editor, file);
                }
                return false;
            } catch {
                event.preventDefault();
                onEditorError();
                return false;
            }
        },
        onChange(editor) {
            if (!readyRef.current) return;
            protect(() => {
                pruneRemovedMedia(editor);
                publishHtml(editor);
            });
        },
    };

    // WangEditor 把 resize 结果写在 .w-e-image-container 的 style 上（width/height），
    // 内部 img 渲染为 width:100%，序列化时高度只有容器 style 里有。在 mouseup
    // （WangEditor 恰好也是此时把尺寸写入 Slate 节点）同步一次到 img 的
    // width/height 属性即可。绝不在拖拽进行中同步：mousemove 高频写 DOM +
    // 强制回流会抢主线程，拖拽明显不跟手。
    // 值没变必须跳过写入：setAttribute 写同值也会触发 Slate 重渲染，白白抖一下。
    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const syncImageDimensions = (image: HTMLImageElement) => {
            if (!image.complete || image.naturalWidth === 0) return;
            const box = image.closest<HTMLElement>('.w-e-image-container');
            const boxWidth = box?.style.width;
            const boxHeight = box?.style.height;
            if (!boxWidth || !boxHeight) return;
            const width = Math.round(parseFloat(boxWidth));
            const height = Math.round(parseFloat(boxHeight));
            if (!width || !height) return;
            if (
                image.getAttribute('width') === String(width) &&
                image.getAttribute('height') === String(height)
            ) return;
            image.setAttribute('width', String(width));
            image.setAttribute('height', String(height));
        };
        const syncAll = () => {
            container.querySelectorAll<HTMLImageElement>('[data-slate-editor] img').forEach(syncImageDimensions);
        };
        const handleMouseup = () => syncAll();
        const handleLoad = (event: Event) => {
            if (event.target instanceof HTMLImageElement) syncImageDimensions(event.target);
        };
        document.addEventListener('mouseup', handleMouseup);
        container.addEventListener('load', handleLoad, true);
        syncAll();
        return () => {
            document.removeEventListener('mouseup', handleMouseup);
            container.removeEventListener('load', handleLoad, true);
        };
    }, [toolbarEditor]);

    // Click-to-preview。第一次点击只让 Slate 选中图片（WangEditor 的拉伸手柄依赖选中态，
    // 拦截或抢焦点都会让选中态丢失）；图片已处于选中态时再点才打开预览。
    // 判定必须挂在 mousedown：click 触发前 Slate 已把选区塌缩、选中类名被移除。
    // 拉伸手柄是 img 的兄弟节点，点手柄 closest('img') 为空，不会误触预览。
    useEffect(() => {
        if (!enableImagePreview) return;
        const handleDocumentMousedown = (event: MouseEvent) => {
            if (event.button !== 0) return;
            const container = containerRef.current;
            const target = event.target instanceof Element ? event.target.closest('img') : null;
            const editable = toolbarEditor?.getEditableContainer?.();
            if (!container || !(target instanceof HTMLImageElement) || !editable?.contains(target)) return;
            if (!target.closest('.w-e-selected-image-container')) return;
            const src = target.currentSrc || target.src;
            if (!src || src.startsWith('data:')) return;
            pendingImagePreviewRef.current = true;
        };
        const handleDocumentClick = (event: MouseEvent) => {
            if (!pendingImagePreviewRef.current) return;
            pendingImagePreviewRef.current = false;
            if (event.button !== 0 || event.defaultPrevented) return;
            const target = event.target instanceof Element ? event.target.closest('img') : null;
            if (!(target instanceof HTMLImageElement)) return;
            const src = target.currentSrc || target.src;
            if (!src || src.startsWith('data:')) return;
            openPreviewModal({ url: src, fileName: target.alt || undefined, kind: 'image' });
        };
        document.addEventListener('mousedown', handleDocumentMousedown, true);
        document.addEventListener('click', handleDocumentClick, true);
        return () => {
            document.removeEventListener('mousedown', handleDocumentMousedown, true);
            document.removeEventListener('click', handleDocumentClick, true);
        };
    }, [enableImagePreview, toolbarEditor]);

    // position: fixed escapes all overflow:hidden/auto ancestors.
    //
    // KEY ISSUE: Ant Design Drawer leaves `transform: translateX(0)` (or similar)
    // on its wrapper element.  Per CSS spec, ANY non-"none" transform creates a
    // containing block for position:fixed descendants — so naive `left: r.left`
    // becomes relative to the Drawer, not the viewport, producing huge offsets.
    //
    // FIX: detect the nearest transform-containing-block ancestor and subtract
    // its viewport offset from the trigger coordinates before assigning left/top.
    //
    // Trigger resolution priority (panel.parentElement is often .w-e-bar, not
    // the specific .w-e-bar-item, so left=0):
    //   1. panel.closest('.w-e-bar-item')   — panel IS a bar-item descendant
    //   2. activeTrigger                    — bar-item recorded at last mousedown
    //   3. panel.previousElementSibling     — sibling bar-item (bar-level append)
    //   4. panel.parentElement              — last resort
    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const cleanups = new Map<HTMLElement, () => void>();
        let activeTrigger: HTMLElement | null = null;
        const recordTrigger = (e: MouseEvent) => {
            const t = (e.target as HTMLElement).closest<HTMLElement>('.w-e-bar-item');
            if (t) activeTrigger = t;
        };
        container.addEventListener('mousedown', recordTrigger, true);

        function findTrigger(panel: HTMLElement): HTMLElement {
            return (
                panel.closest<HTMLElement>('.w-e-bar-item') ??
                activeTrigger ??
                (panel.previousElementSibling instanceof HTMLElement ? panel.previousElementSibling : null) ??
                panel.parentElement ??
                panel
            );
        }

        function getScrollParents(el: HTMLElement): (HTMLElement | Window)[] {
            const result: (HTMLElement | Window)[] = [];
            let cur: HTMLElement | null = el.parentElement;
            while (cur && cur !== document.documentElement) {
                const { overflow, overflowX, overflowY } = window.getComputedStyle(cur);
                if (/auto|scroll|overlay/.test(overflow + overflowX + overflowY)) result.push(cur);
                cur = cur.parentElement;
            }
            result.push(window);
            return result;
        }

        // Returns the nearest ancestor that is a containing block for position:fixed.
        // Any ancestor with transform/filter/perspective != 'none' qualifies.
        function getFixedContainingBlock(el: HTMLElement): HTMLElement | null {
            let cur: HTMLElement | null = el.parentElement;
            while (cur && cur !== document.documentElement) {
                const s = window.getComputedStyle(cur);
                if (
                    s.transform !== 'none' ||
                    s.filter   !== 'none' ||
                    s.perspective !== 'none' ||
                    s.willChange.split(',').some((v) => /transform|perspective|filter/.test(v.trim()))
                ) return cur;
                cur = cur.parentElement;
            }
            return null;
        }

        function fixPanel(panel: HTMLElement) {
            const trigger = findTrigger(panel);
            // Cache containing-block element; it won't change for the panel's lifetime.
            const cb = getFixedContainingBlock(panel);

            function reposition() {
                const r = trigger.getBoundingClientRect();
                const isUpward = !!panel.closest('.w-e-bar-bottom');
                // Re-read cbRect each call — the containing block itself may scroll.
                const cbRect = cb
                    ? cb.getBoundingClientRect()
                    : { left: 0, top: 0, bottom: window.innerHeight };

                const panelWidth = panel.offsetWidth;
                const panelHeight = panel.offsetHeight;
                const anchorLeft = panel.classList.contains('rte-more-panel') ? r.right - panelWidth : r.left;
                const x = Math.max(8, Math.min(anchorLeft, window.innerWidth - panelWidth - 8));
                const preferAbove = isUpward || (r.bottom + panelHeight + 4 > window.innerHeight && r.top > panelHeight + 4);
                const y = Math.max(8, Math.min(preferAbove ? r.top - panelHeight - 4 : r.bottom + 4, window.innerHeight - panelHeight - 8));
                const left = `${x - cbRect.left}px`;
                const top = `${y - cbRect.top}px`;
                const bottom = 'auto';

                // Guard: skip if already correct to prevent observer→reposition→observer loop.
                if (
                    panel.style.position === 'fixed' &&
                    panel.style.left   === left &&
                    panel.style.top    === top &&
                    panel.style.bottom === bottom
                ) return;

                panel.style.position = 'fixed';
                panel.style.margin   = '0';
                panel.style.width    = 'max-content';
                panel.style.left     = left;
                panel.style.right    = 'auto';
                panel.style.top      = top;
                panel.style.bottom   = bottom;
            }

            reposition();
            // WangEditor may defer its own positioning via rAF/setTimeout — override after it runs.
            requestAnimationFrame(reposition);

            // Re-apply whenever WangEditor mutates the panel's style attribute.
            const styleObserver = new MutationObserver(reposition);
            styleObserver.observe(panel, { attributes: true, attributeFilter: ['style'] });

            const scrollParents = getScrollParents(trigger);
            window.addEventListener('resize', reposition);
            for (const el of scrollParents) {
                el.addEventListener('scroll', reposition, { passive: true });
            }
            cleanups.set(panel, () => {
                styleObserver.disconnect();
                window.removeEventListener('resize', reposition);
                for (const el of scrollParents) el.removeEventListener('scroll', reposition);
                cleanups.delete(panel);
            });
        }

        const observer = new MutationObserver((mutations) => {
            for (const { addedNodes, removedNodes } of mutations) {
                removedNodes.forEach((node) => {
                    if (!(node instanceof HTMLElement)) return;
                    if (node.matches(PANEL_SELECTOR)) cleanups.get(node)?.();
                    node.querySelectorAll<HTMLElement>(PANEL_SELECTOR).forEach((n) => cleanups.get(n)?.());
                });
                addedNodes.forEach((node) => {
                    if (!(node instanceof HTMLElement)) return;
                    if (node.matches(PANEL_SELECTOR)) fixPanel(node);
                    else node.querySelectorAll<HTMLElement>(PANEL_SELECTOR).forEach(fixPanel);
                });
            }
        });

        observer.observe(container, { childList: true, subtree: true });
        return () => {
            observer.disconnect();
            container.removeEventListener('mousedown', recordTrigger, true);
            cleanups.forEach((fn) => fn());
        };
    }, []);

    useEffect(() => {
        disposedRef.current = false;
        return () => {
            disposedRef.current = true;
            readyRef.current = false;
            // Keep Files and blob URLs above this subtree so error recovery can retry uploads.
            for (const upload of pendingUploadsRef.current.values()) {
                upload.controller.abort();
                upload.controller = new AbortController();
                upload.task = null;
            }
            const editor = editorRef.current;
            if (editor) {
                // WangEditor 5 removes the selection listener on destroy but leaves its
                // throttled trailing callback queued. Cancel it before the instance is removed.
                try {
                    const textarea = DomEditor.getTextarea(editor) as unknown as {
                        onDOMSelectionChange?: { cancel: () => void };
                    };
                    textarea.onDOMSelectionChange?.cancel();
                    editor.destroy();
                } catch { console.warn('[RichTextEditor] 编辑器清理失败'); }
            }
            editorRef.current = null;
        };
    }, []);

    return (
        <div
            ref={containerRef}
            className={showToolbar ? 'rte-autogrow rte-boxed' : 'rte-autogrow'}
            style={{
                border: showToolbar ? undefined : 0,
                borderRadius: showToolbar ? undefined : 8,
                background: showToolbar ? undefined : 'var(--color-cmpt-input,var(--app-surface-alt))',
                '--w-e-textarea-bg-color': showToolbar ? undefined : 'var(--color-cmpt-input,var(--app-surface-alt))',
                '--w-e-textarea-slight-color': showToolbar ? undefined : 'var(--color-text-text-secondary,var(--app-text-secondary))',
                overflow: showToolbar ? 'visible' : 'hidden',
            } as CSSProperties}
            onMouseDownCapture={(e) => {
                mousedownInsideRef.current = Boolean(containerRef.current?.contains(e.target as Node));
            }}
            onBlur={(e) => {
                if (!onBlur) return;
                const container = e.currentTarget;
                window.setTimeout(() => {
                    if (disposedRef.current) return;
                    // 图片预览弹窗开着时，焦点必然被它的 focus trap 拿走，但用户并没有离开编辑。
                    // 这里不消费 mousedownInsideRef：弹窗关掉后若再触发一次 blur，
                    // 下面的分支还能据此把焦点还给编辑器。
                    if (usePreviewModalStore.getState().open) return;
                    // 焦点仍在容器内：点击容器内可聚焦元素（工具栏按钮等），或点击容器内
                    // 空白后外层 onClick 已把焦点放回编辑器。视为未离开编辑器。
                    const active = document.activeElement;
                    if (active instanceof Node && container.contains(active)) {
                        mousedownInsideRef.current = false;
                        return;
                    }
                    // 焦点停在编辑器自己的浮层或弹窗里（图片预览、链接面板），同样算没离开
                    if (active instanceof Element && active.closest(RICH_TEXT_LAYER_SELECTOR)) {
                        return;
                    }
                    const next = e.relatedTarget;
                    if (next instanceof Node) {
                        if (container.contains(next)) {
                            mousedownInsideRef.current = false;
                            return;
                        }
                        if (next instanceof Element && next.closest(RICH_TEXT_LAYER_SELECTOR)) {
                            mousedownInsideRef.current = false;
                            return;
                        }
                    }
                    // 最后一次 mousedown 发生在容器内（点击工具栏间隙、文本区下方空白等
                    // 不可聚焦位置），relatedTarget 为 null。保持编辑模式，并把焦点还给
                    // 编辑器——否则焦点已丢失到 body，用户之后再点击容器外不会触发 blur，
                    // 保存将永远不会执行。
                    if (mousedownInsideRef.current) {
                        mousedownInsideRef.current = false;
                        protect(() => editorRef.current?.focus());
                        return;
                    }
                    protect(onBlur);
                }, 0);
            }}
        >
            {pendingUploadsRef.current.size > 0 ? (
                <div className="px-3 py-2 text-[13px] text-[var(--app-text-secondary)]" aria-live="polite">
                    {[...pendingUploadsRef.current.values()].some((upload) => upload.task) ? <div role="status">媒体上传中…</div> : null}
                    {[...pendingUploadsRef.current.entries()].filter(([, upload]) => upload.error).map(([url, upload]) => (
                        <div key={url} className="flex items-center gap-2" role="alert">
                            <span>{upload.file.name} 上传失败</span>
                            <button type="button" disabled={disabled} onClick={() => {
                                const editor = editorRef.current;
                                if (editor) runUpload(editor, url, upload);
                            }}>重试</button>
                            <button type="button" disabled={disabled} onClick={() => {
                                const editor = editorRef.current;
                                if (!editor) return;
                                const entries = [...SlateNode.descendants(editor)].reverse();
                                for (const [node, path] of entries) {
                                    if ((isImageNode(node) || isVideoNode(node)) && node.src === url) {
                                        SlateTransforms.removeNodes(editor, { at: path });
                                    }
                                }
                                forgetUpload(url);
                                refreshUploads();
                                publishHtml(editor);
                            }}>移除</button>
                        </div>
                    ))}
                </div>
            ) : null}
            {showToolbar ? (
                <CompactRichTextToolbar editor={toolbarEditor} toolbarKeys={toolbarKeys ?? DEFAULT_TOOLBAR_KEYS} onError={onEditorError} />
            ) : null}
            <div
                style={{
                    minHeight: `${minHeight}px`,
                    cursor: 'text',
                    borderRadius: showToolbar ? '0 0 6px 6px' : '8px',
                    padding: showToolbar ? undefined : 12,
                }}
                onClick={(e) => {
                    const editor = editorRef.current;
                    if (!editor) return;
                    protect(() => editor.focus());
                    // 点击 editable 之外的空白区域时，把选区收到文档末尾以取消高亮选中
                    const editableEl = editor.getEditableContainer?.();
                    if (editableEl && !editableEl.contains(e.target as Node)) {
                        try {
                            SlateTransforms.select(editor, SlateEditor.end(editor, []));
                        } catch { /* empty editor */ }
                    }
                }}
            >
                <Editor
                    defaultConfig={editorConfig}
                    value={editorHtml}
                    onCreated={(editor) => {
                        editorRef.current = editor;
                        setToolbarEditor(editor);
                        setTimeout(() => {
                            if (disposedRef.current || editorRef.current !== editor) return;
                            readyRef.current = true;
                            if (autoFocus) protect(() => editor.focus());
                        }, 0);
                        // capture 阶段拦截，优先于 WangEditor 自身的 dragstart handler，
                        // 防止其内部 drag-and-drop 在第二次拖拽时丢失 Slate 节点。
                        const root = editor.getEditableContainer?.();
                        if (root) {
                            root.addEventListener('dragstart', (e) => {
                                if ((e.target as HTMLElement)?.tagName === 'IMG') e.preventDefault();
                            }, true);
                        }
                    }}
                    style={{ minHeight: `${minHeight}px` }}
                />
            </div>
        </div>
    );
});

/** Keep recovery state outside the vendor subtree, including when initialization throws. */
export const RichTextEditor = forwardRef<RichTextEditorHandle, RichTextEditorProps>(function RichTextEditor(props, ref) {
    const contentRef = useRef<RichTextEditorHandle>(null);
    const uploadsRef = useRef(new Map<string, MediaUpload>());
    useEffect(() => () => {
        for (const [url, upload] of uploadsRef.current) {
            upload.controller.abort();
            URL.revokeObjectURL(url);
        }
        uploadsRef.current.clear();
    }, []);
    const draftRef = useRef(props.value ?? '');
    const failedRef = useRef(false);
    const [failed, setFailed] = useState(false);
    const [exited, setExited] = useState(false);
    const [attempt, setAttempt] = useState(0);
    const [recoveryDraft, setRecoveryDraft] = useState<string>();
    useEffect(() => {
        draftRef.current = props.value ?? '';
        setRecoveryDraft(undefined);
    }, [props.value]);
    const fail = useCallback(() => {
        failedRef.current = true;
        setFailed(true);
    }, []);
    useImperativeHandle(ref, () => ({
        async getHtmlAfterUploads() {
            if (failedRef.current || !contentRef.current) throw new Error('编辑器异常，请重试后再保存');
            const html = await contentRef.current.getHtmlAfterUploads();
            if (failedRef.current) throw new Error('编辑器异常，请重试后再保存');
            return html;
        },
    }), []);
    const retry = () => {
        setRecoveryDraft(draftRef.current);
        failedRef.current = false;
        setFailed(false);
        setExited(false);
        setAttempt((value) => value + 1);
    };
    const fallback = failed ? (
        <div className="flex flex-col gap-2 p-3" onBlur={(event) => event.stopPropagation()}>
            <div role="alert">编辑器暂时无法使用，内容已保留，尚未自动保存。</div>
            <div className="flex gap-3">
                <button type="button" className="cursor-pointer" onClick={retry}>重试编辑</button>
                {!exited && props.onCancel && <button type="button" className="cursor-pointer" onClick={() => {
                    setExited(true);
                    props.onCancel?.();
                }}>退出编辑</button>}
            </div>
            <RichTextHtmlPreview className="rich-text-html-content" html={normalizeRichTextEditorHtml(draftRef.current)} />
        </div>
    ) : null;
    return (
        <RichTextEditorBoundary key={attempt} fallback={fallback} onError={fail}>
            {failed ? fallback : (
                <RichTextEditorContent
                    {...props}
                    ref={contentRef}
                    value={recoveryDraft ?? props.value}
                    onEditorError={fail}
                    uploads={uploadsRef.current}
                    onChange={(html) => {
                        if (failedRef.current) return;
                        draftRef.current = html;
                        setRecoveryDraft(html);
                        props.onChange?.(html);
                    }}
                    onBlur={() => { if (!failedRef.current) props.onBlur?.(); }}
                />
            )}
        </RichTextEditorBoundary>
    );
});

/** Read-only HTML from RichTextEditor — styles live in RichTextEditor.css */
export { RICH_TEXT_HTML_PREVIEW_CLASS as RICH_TEXT_HTML_CONTENT_CLASS } from './richTextHtml';
export const RICH_TEXT_HTML_CONTENT_CLASS_WITH_PROSE = 'rich-text-html-content prose prose-sm min-w-0 max-w-full';
