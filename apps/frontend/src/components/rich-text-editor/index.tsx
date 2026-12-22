import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState, type CSSProperties } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import type { Editor } from '@tiptap/core';
import { previewImageFromEvent } from '@/components/richTextImagePreview';
import { usePreviewModalStore } from '@/components/GlobalPreviewModal/store';
import { findUnsupportedMarkdown, pastedMarkdownHtml } from './markdown';
import { createExtensions } from './extensions';
import { executeTool, formatShortcut, getSlashState, SLASH_COMMANDS, type SlashState, type ToolKey } from './commands';
import { assertContentPreserved, prepareHtml, serializeHtml } from './html';
import { useMediaUploads } from './useMediaUploads';
import { useBrokenImageFallback } from './imageFallback';
import { Toolbar } from './Toolbar';
import { TableToolbar } from './TableToolbar';
import { SelectionMenu } from './SelectionMenu';
import { EditorTip } from './EditorTip';
import { EditorStatus } from './EditorStatus';
import { EditorBoundary } from './EditorBoundary';
import { IconMaximize, IconTrash } from '@/ui/icons';
import { VIDEO_TYPES } from './api';
import type { RichTextEditorHandle, RichTextEditorProps } from './types';
import '@/components/markdown/markdownTypography.css';
import './style.css';
export type { RichTextEditorHandle, RichTextEditorProps } from './types';
export { compatibleEditorHtml } from './html';
export { SLASH_HINT } from './extensions';
export { CodeBlockPreview } from './codeBlock';
export { EditorStatus } from './EditorStatus';
export { useOptimisticDescriptionSave } from './useOptimisticDescriptionSave';

const MARKDOWN_COMMANDS = SLASH_COMMANDS.filter(command => command.key !== 'uploadVideo');
const isMedia = (file: File, markdown: boolean) => file.type.startsWith('image/') || (!markdown && file.type.startsWith('video/'));

/** 试点独立于旧编辑器；公共接口默认读写 HTML（markdown 模式读写 Markdown），并等待行内媒体上传后再保存。 */
const EditorBody = forwardRef<RichTextEditorHandle, RichTextEditorProps>(function RichTextEditor({
    value = '', format = 'html', disabled = false, onChange, onCharacterCountChange, onBlur, onCancel, projectId, imageUpload, placeholder = '', minHeight = 280,
    autoFocus = false, focusAt, showToolbar = true, variant = 'boxed', enableImagePreview = true, status,
}, ref) {
    const root = useRef<HTMLDivElement>(null);
    const imageInput = useRef<HTMLInputElement>(null);
    const videoInput = useRef<HTMLInputElement>(null);
    const initial = useRef(value);
    const changed = useRef(false);
    // 最近一次通过 onChange 发出的值：受控回传时直接比对，不再重新序列化整篇文档（大文档每次按键省一次序列化）。
    const emitted = useRef<string | null>(null);
    const applying = useRef(false);
    const [error, setError] = useState('');
    const [revision, setRevision] = useState(0);
    const [slash, setSlash] = useState<(SlashState & { x: number; y: number }) | null>(null);
    const [selected, setSelected] = useState(0);
    const dismissed = useRef<string | null>(null);
    // 悬停图片时右上角的操作条（放大、删除）；位置相对编辑器根节点。
    const [imageTools, setImageTools] = useState<{ img: HTMLImageElement; top: number; right: number } | null>(null);
    const markdown = format === 'markdown';
    const media = useMediaUploads({ projectId, imageUpload });
    const latest = useRef({ onChange, disabled, media }); latest.current = { onChange, disabled, media };
    const slashRef = useRef(slash); slashRef.current = slash;
    const selectedRef = useRef(selected); selectedRef.current = selected;
    const choices = useMemo(() => slash ? (markdown ? MARKDOWN_COMMANDS : SLASH_COMMANDS).filter(command => `${command.label} ${command.search}`.toLowerCase().includes(slash.query.toLowerCase())) : [], [slash?.query, markdown]);
    const choicesRef = useRef(choices); choicesRef.current = choices;
    const editorRef = useRef<Editor | null>(null);
    const updateSlash = (editor: Editor) => {
        const next = getSlashState(editor);
        const signature = next ? `${next.from}:${next.to}:${next.query}` : '';
        if (!next) { setSlash(null); dismissed.current = null; return; }
        if (signature === dismissed.current) return;
        if (slashRef.current?.query !== next.query) setSelected(0);
        try {
            const coords = editor.view.coordsAtPos(next.to);
            const bounds = root.current?.getBoundingClientRect();
            if (bounds) {
                const below = window.innerHeight - coords.bottom;
                const y = below < 180 && coords.top > 200 ? coords.top - bounds.top - Math.min(280, coords.top - 16) : coords.bottom - bounds.top + 4;
                setSlash({ ...next, x: Math.max(0, Math.min(coords.left - bounds.left, bounds.width - 240)), y });
            }
        } catch { setSlash({ ...next, x: 12, y: 80 }); }
    };
    const closeSlash = () => { const state = slashRef.current; if (state) dismissed.current = `${state.from}:${state.to}:${state.query}`; setSlash(null); };
    const upload = (kind: 'image' | 'video') => (kind === 'image' ? imageInput : videoInput).current?.click();
    const choose = (key: string) => {
        const editor = editorRef.current; const state = slashRef.current;
        if (!editor || !state || !editor.isEditable) return;
        editor.chain().focus().deleteRange({ from: state.from, to: state.to }).run();
        setSlash(null);
        if (key === 'paragraph') editor.commands.setParagraph();
        else if (/^h[1-3]$/.test(key)) editor.commands.setHeading({ level: Number(key[1]) as 1 | 2 | 3 });
        else if (key === 'uploadImage' || key === 'uploadVideo') upload(key === 'uploadImage' ? 'image' : 'video');
        else executeTool(editor, key as ToolKey);
    };
    const chooseRef = useRef(choose); chooseRef.current = choose;
    const extensions = useMemo(() => createExtensions(placeholder, { slashHint: variant === 'seamless', markdown }), [placeholder, variant, markdown]);
    const readValue = (editor: Editor) => markdown ? editor.getMarkdown() : serializeHtml(editor.getHTML());
    const checkContent = (editor: Editor, source: string) => {
        if (!markdown) { assertContentPreserved(prepareHtml(source), editor.getHTML()); return; }
        const unsupported = findUnsupportedMarkdown(source);
        if (unsupported.length) throw new Error(`文档包含${unsupported.join('、')}，在线编辑会改写这些内容，请下载后修改再重新上传`);
        // 兜底：解析结果不符合编辑器结构时编辑会报错，同样只读并引导下载修改。
        try { editor.state.doc.check(); }
        catch { throw new Error('文档包含暂不支持在线编辑的结构，请下载后修改再重新上传'); }
    };
    const editor = useEditor({
        extensions, editable: !disabled,
        ...(markdown ? { content: value, contentType: 'markdown' as const } : { content: prepareHtml(value) }),
        immediatelyRender: true, shouldRerenderOnTransaction: false,
        onCreate: ({ editor }) => {
            try { checkContent(editor, value); }
            catch (cause) { setError((cause as Error).message); editor.setEditable(false, false); }
            // 进入编辑不滚动容器；聚焦推迟到提交之后，否则 React 提交收尾的焦点恢复会把滚动容器拉回旧位置，整体跳动。
            if (autoFocus) window.requestAnimationFrame(() => {
                if (editor.isDestroyed) return;
                // 无框模式下编辑态与预览排版一致，点击处坐标可直接映射为光标位置（同 Linear）。
                let hit: { pos: number } | null = null;
                try { hit = focusAt ? editor.view.posAtCoords({ left: focusAt.x, top: focusAt.y }) : null; } catch { /* 坐标不可映射时放到末尾 */ }
                editor.commands.focus(hit ? hit.pos : autoFocus === 'start' ? 'start' : 'end', { scrollIntoView: false });
            });
        },
        onUpdate: ({ editor, transaction }) => {
            // Markdown 文档：只由插件补齐结构（如代码块后的尾段落）的变更不算用户修改，否则打开即被判为已改并重排全文。
            if (!applying.current && !(markdown && !transaction.docChanged)) {
                changed.current = true;
                const next = editor.isEmpty ? '' : readValue(editor);
                emitted.current = next;
                latest.current.onChange?.(next);
            }
            setRevision(n => n + 1); updateSlash(editor);
        },
        onSelectionUpdate: ({ editor }) => updateSlash(editor),
        onTransaction: () => setRevision(n => n + 1),
        editorProps: {
            attributes: { class: 'crte-content', role: 'textbox', 'aria-label': placeholder || '富文本编辑器', 'aria-multiline': 'true' },
            handleKeyDown: (view, event) => {
                if (event.isComposing || view.composing || !slashRef.current) return false;
                if (event.key === 'Escape') { event.stopPropagation(); closeSlash(); return true; }
                const list = choicesRef.current;
                if (!list.length) return false;
                if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                    setSelected((selectedRef.current + (event.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length); return true;
                }
                if (event.key === 'Enter') { chooseRef.current(list[selectedRef.current % list.length].key); return true; }
                return false;
            },
            handlePaste: (_view, event) => {
                const files = Array.from(event.clipboardData?.files ?? []).filter(file => isMedia(file, markdown));
                if (!editorRef.current || !editorRef.current.isEditable) return false;
                if (files.length) { latest.current.media.add(editorRef.current, files); return true; }
                const richHtml = event.clipboardData?.getData('text/html');
                if (richHtml) { editorRef.current.commands.insertContent(prepareHtml(richHtml)); return true; }
                const html = pastedMarkdownHtml(event.clipboardData?.getData('text/plain') ?? '');
                if (!html) return false;
                editorRef.current.commands.insertContent(prepareHtml(html)); return true;
            },
            handleDrop: (_view, event, _slice, moved) => {
                const files = Array.from(event.dataTransfer?.files ?? []).filter(file => isMedia(file, markdown));
                if (moved || !files.length || !editorRef.current) return false;
                latest.current.media.add(editorRef.current, files); return true;
            },
        },
    });
    editorRef.current = editor;
    const doc = editor?.state.doc;
    useEffect(() => {
        if (doc && onCharacterCountChange) {
            const text = doc.textContent.replace(/\s/gu, '');
            onCharacterCountChange(Array.from(text).length);
        }
    }, [doc, onCharacterCountChange]);
    useEffect(() => { editor?.setEditable(!disabled && !error, false); if (disabled) setSlash(null); }, [editor, disabled, error]);
    useEffect(() => {
        if (!editor || value === emitted.current || (value === initial.current && !changed.current) || value === readValue(editor)) return;
        // 受控草稿的回传不重建状态、选择和撤销栈；外部清空（如表单重置）除外。
        if (changed.current && value) return;
        changed.current = false;
        initial.current = value;
        applying.current = true;
        if (markdown) editor.commands.setContent(value, { emitUpdate: false, contentType: 'markdown' });
        else editor.commands.setContent(prepareHtml(value), { emitUpdate: false });
        try { checkContent(editor, value); }
        catch (cause) { setError((cause as Error).message); }
        applying.current = false;
    }, [editor, value]);
    const readHtml = useRef<() => Promise<string>>(async () => '');
    readHtml.current = async () => {
        if (!editor || error) throw new Error(error || '编辑器尚未就绪');
        const html = await media.read(editor);
        // 未修改时原样返回，避免只是打开过就把文档重新排版。
        if (!changed.current) return initial.current;
        return editor.isEmpty ? '' : markdown ? editor.getMarkdown() : serializeHtml(html);
    };
    // 页面保存钩子用引用身份识别编辑会话；保存中重渲染不能更换 handle。
    useImperativeHandle(ref, () => ({ getHtmlAfterUploads: () => readHtml.current() }), []);
    useEffect(() => {
        root.current?.querySelector('.crte-slash [aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
    }, [selected, slash?.query]);
    const placeImageTools = (img: HTMLImageElement | null) => {
        const bounds = root.current?.getBoundingClientRect();
        if (!img || !bounds || !img.isConnected) { setImageTools(null); return; }
        const rect = img.getBoundingClientRect();
        setImageTools({ img, top: rect.top - bounds.top + 6, right: bounds.right - rect.right + 6 });
    };
    useEffect(() => {
        // 图片缩放、内容变化后同步操作条位置。
        if (imageTools) placeImageTools(imageTools.img.isConnected ? imageTools.img : null);
    }, [revision]);
    const deleteImage = (img: HTMLImageElement) => {
        if (!editor || !editor.isEditable) return;
        try {
            const pos = editor.view.posAtDOM(img, 0);
            const $pos = editor.state.doc.resolve(pos);
            const node = editor.state.doc.nodeAt(pos)?.type.name === 'image' ? { from: pos, size: editor.state.doc.nodeAt(pos)!.nodeSize }
                : $pos.nodeBefore?.type.name === 'image' ? { from: pos - $pos.nodeBefore.nodeSize, size: $pos.nodeBefore.nodeSize } : null;
            if (node) editor.chain().focus().deleteRange({ from: node.from, to: node.from + node.size }).run();
        } catch { /* 节点已不在文档中 */ }
        setImageTools(null);
    };
    // 断图显示统一占位块；root 在编辑器创建后才挂载。
    useBrokenImageFallback(root, [editor]);
    if (!editor) return null;
    // 编辑器内所有提示（不兼容内容、媒体校验、上传中、上传失败）与页面状态统一显示在工具栏右侧；无框模式浮在内容区右上角。
    const failedJobs = media.jobs.filter(job => job.error);
    const notices = <>
        {error ? <EditorStatus tone="error" message={error} actions={onCancel ? [{ label: '取消编辑', onClick: onCancel }] : []} /> : null}
        {!error && failedJobs.length ? <EditorStatus tone="error" message={failedJobs.length === 1 ? `${failedJobs[0].file.name} 上传失败` : `${failedJobs.length} 个文件上传失败`} actions={[
            { label: '重试', disabled, onClick: () => failedJobs.forEach(job => media.retry(editor, job)) },
            { label: '移除', disabled, onClick: () => failedJobs.forEach(job => media.discard(editor, job)) },
        ]} /> : null}
        {!error && !failedJobs.length && media.message ? <EditorStatus tone="error" message={media.message} /> : null}
        {!error && !failedJobs.length && !media.message && media.jobs.some(job => job.task) ? <EditorStatus tone="progress" message="媒体上传中…" /> : null}
        {status}
    </>;
    const seamless = variant === 'seamless';
    // markdown 模式挂全站 Markdown 排版（markdownTypography.css），与 .md 文档预览一致。
    const rootClass = ['crte', seamless && 'crte-seamless', markdown && 'crte-markdown markdown-typography'].filter(Boolean).join(' ');
    return <div ref={root} className={rootClass} style={{ '--crte-min-height': `${minHeight}px` } as CSSProperties} data-editor-engine="tiptap" data-revision={revision}
        onBlur={event => {
            const target = event.relatedTarget;
            window.setTimeout(() => {
                if (!root.current || usePreviewModalStore.getState().open) return;
                if (target instanceof Node && root.current.contains(target)) return;
                if (document.activeElement && root.current.contains(document.activeElement)) return;
                onBlur?.();
            }, 0);
        }}>
        {showToolbar && !seamless ? <Toolbar editor={editor} disabled={disabled || !!error} onUpload={upload} trailing={notices} /> : <div className="crte-notices">{notices}</div>}
        <div style={{ minHeight } as CSSProperties} onClick={event => {
            if (enableImagePreview) previewImageFromEvent(event.target);
        }} onMouseOver={event => {
            const img = event.target instanceof HTMLElement ? event.target.closest('.tiptap img:not(.ProseMirror-separator)') : null;
            if (img instanceof HTMLImageElement) { if (img !== imageTools?.img) placeImageTools(img); }
            else if (imageTools && !(event.target instanceof HTMLElement && event.target.closest('[data-resize-container]'))) setImageTools(null);
        }} onMouseLeave={event => {
            if (!(event.relatedTarget instanceof Node && root.current?.querySelector('.crte-image-tools')?.contains(event.relatedTarget))) setImageTools(null);
        }}><EditorContent editor={editor} /></div>
        {imageTools && !disabled && !error ? <div className="crte-image-tools" role="toolbar" aria-label="图片操作" style={{ top: imageTools.top, right: imageTools.right }}
            onMouseLeave={event => { if (!(event.relatedTarget instanceof Node && imageTools.img.contains(event.relatedTarget)) && event.relatedTarget !== imageTools.img) setImageTools(null); }}>
            <EditorTip label="放大查看"><button type="button" aria-label="放大查看" onMouseDown={event => event.preventDefault()} onClick={() => previewImageFromEvent(imageTools.img)}><IconMaximize size={14} stroke={1.7} aria-hidden /></button></EditorTip>
            <span className="crte-image-tools-divider" aria-hidden />
            <EditorTip label="删除图片"><button type="button" aria-label="删除图片" onMouseDown={event => event.preventDefault()} onClick={() => deleteImage(imageTools.img)}><IconTrash size={14} stroke={1.7} aria-hidden /></button></EditorTip>
        </div> : null}
        <input ref={imageInput} type="file" accept="image/*" multiple hidden aria-label="选择上传图片" onChange={event => { media.add(editor, Array.from(event.target.files ?? [])); event.target.value = ''; }} />
        {markdown ? null : <input ref={videoInput} type="file" accept={VIDEO_TYPES.join(',')} multiple hidden aria-label="选择上传视频" onChange={event => { media.add(editor, Array.from(event.target.files ?? [])); event.target.value = ''; }} />}
        {slash && !disabled && !error ? <div className="crte-panel crte-slash" role="listbox" aria-label="编辑命令" style={{ left: slash.x, top: slash.y }}>
            {choices.length ? choices.map((command, index) => {
                const Icon = command.icon;
                return <div key={command.key} role="none">
                    {index > 0 && choices[index - 1].group !== command.group ? <div className="crte-slash-divider" role="separator" /> : null}
                    <button id={`crte-command-${command.key}`} type="button" role="option" aria-selected={index === selected} onMouseDown={event => event.preventDefault()} onClick={() => choose(command.key)}>
                        <Icon className="crte-slash-icon" size={16} stroke={1.6} aria-hidden />
                        <span className="crte-slash-label">{command.label}</span>
                        {command.shortcut ? <kbd className="crte-slash-shortcut">{formatShortcut(command.shortcut)}</kbd> : null}
                    </button>
                </div>;
            }) : <div className="crte-status">无匹配命令</div>}
        </div> : null}
        {!error ? <SelectionMenu editor={editor} disabled={disabled} /> : null}
        {editor.isActive('table') && !error ? <TableToolbar editor={editor} root={root} disabled={disabled} /> : null}
    </div>;
});

export const RichTextEditor = forwardRef<RichTextEditorHandle, RichTextEditorProps>(function RichTextEditor(props, ref) {
    return <EditorBoundary onCancel={props.onCancel}><EditorBody {...props} ref={ref} /></EditorBoundary>;
});
