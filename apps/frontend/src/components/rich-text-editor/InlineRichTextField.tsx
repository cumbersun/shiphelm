import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react';
import { EmptyState } from '@/ui/EmptyState';
import { DetailDescriptionPreview } from '@/ui/DetailDescriptionPreview';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { RICH_TEXT_HTML_PREVIEW_CLASS, isInsideRichTextOverlay, sanitizeRichTextHtml } from '@/components/richTextHtml';
import { previewImageFromEvent } from '@/components/richTextImagePreview';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { RichTextEditor } from './index';
import { CodeBlockPreview } from './codeBlock';
import { EditorStatus } from './EditorStatus';
import { SLASH_HINT } from './extensions';
import { compatibleEditorHtml } from './html';
import { useBrokenImageFallback } from './imageFallback';
import { useOptimisticDescriptionSave } from './useOptimisticDescriptionSave';

export interface InlineRichTextFieldHandle {
    edit: () => void;
    getValue: () => string;
    /** 编辑中时保存并退出；未在编辑返回 true，校验失败返回 false。 */
    save: () => Promise<boolean>;
    isEditing: () => boolean;
}

export interface InlineRichTextFieldProps {
    /** 实体标识；切换实体时丢弃上一条的编辑会话与保存状态。 */
    ownerId: string;
    /** 服务端已保存的 HTML。 */
    value: string;
    readOnly?: boolean;
    minHeight?: number;
    /** 编辑器与空白预览的占位文案，如「请输入需求描述」。 */
    placeholder: string;
    /** 可编辑预览的无障碍名称，如「编辑需求描述」。 */
    ariaLabel: string;
    /** 只读且为空时的文案。 */
    emptyLabel?: string;
    previewContent?: ReactNode;
    wrapPreviewTables?: boolean;
    savedMessage?: string;
    onDraftDirtyChange?: (dirty: boolean) => void;
    onCharacterCountChange?: (count: number) => void;
    /** 设置后清空内容不保存，提示该文案。 */
    requiredMessage?: string;
    /** 额外校验，不通过时抛出带文案的 Error，编辑器保持打开。 */
    validate?: (html: string) => void;
    /** 保存前规整（如去除首尾空白）。 */
    normalize?: (html: string) => string;
    persist: (html: string) => Promise<unknown>;
    projectId?: string | null;
    imageUpload?: (file: File) => Promise<{ url: string }>;
    /** 编辑器外也属于本次编辑的操作区，聚焦时继续保留草稿。 */
    editingActionRef?: RefObject<HTMLElement | null>;
    onEditStart?: () => void;
    onEditingChange?: (editing: boolean) => void;
    /** 编辑态下方的附加内容（如字数统计），参数为当前草稿。 */
    renderFooter?: (draft: string) => ReactNode;
}

/** 最近的纵向滚动容器；进入编辑时用于保持滚动位置。 */
function closestScroller(element: HTMLElement): HTMLElement | null {
    for (let node = element.parentElement; node; node = node.parentElement) {
        if (/(auto|scroll)/.test(getComputedStyle(node).overflowY)) return node;
    }
    return null;
}

/** 预览代码块与编辑器同一外框（行号、语言、复制），切换编辑不变样。 */
const renderCodeBlock = (code: string, language?: string) => <CodeBlockPreview code={code} language={language} />;
// crte-preview：与新编辑器共用排版，进入/退出编辑不抖动（样式见 style.css）。
const PREVIEW_CLASS = `${RICH_TEXT_HTML_PREVIEW_CLASS} crte-preview`;

/**
 * 详情页长文本的统一交互（参考 Linear）：预览即排版一致的编辑区，点击处直接落光标；
 * 失焦后乐观保存并回到预览，右上角提示保存中/失败重试。需求、项目、任务、BUG、反馈描述共用。
 */
export const InlineRichTextField = forwardRef<InlineRichTextFieldHandle, InlineRichTextFieldProps>(function InlineRichTextField({
    ownerId, value, readOnly = false, minHeight = 32, placeholder, ariaLabel, previewContent, wrapPreviewTables, emptyLabel = '暂无描述', savedMessage = '已保存', requiredMessage, validate, normalize,
    persist, projectId, imageUpload, editingActionRef, onEditStart, onEditingChange, onDraftDirtyChange, onCharacterCountChange, renderFooter,
}, ref) {
    const [editing, setEditing] = useState(false);
    // 预览态点击位置，进入编辑后光标落在同一处。
    const [focusAt, setFocusAt] = useState<{ x: number; y: number }>();
    const [draft, setDraft] = useState(value);
    const editingRef = useRef(false);
    editingRef.current = editing;
    const editorRef = useRef<HTMLDivElement | null>(null);
    const scheduledRef = useRef(false);
    const clearedRef = useRef(false);
    const ownerRef = useRef(ownerId);
    const unsavedRef = useRef(false);
    const latest = useRef({ onEditingChange }); latest.current = { onEditingChange };

    useEffect(() => { if (readOnly) setEditing(false); }, [readOnly]);
    useEffect(() => { latest.current.onEditingChange?.(editing); }, [editing]);
    useEffect(() => () => latest.current.onEditingChange?.(false), []);

    useEffect(() => {
        const changedOwner = ownerRef.current !== ownerId;
        ownerRef.current = ownerId;
        // 后台保存中或保存失败时保留本地草稿，不被服务端旧值覆盖。
        if (!changedOwner && (clearedRef.current || editingRef.current || unsavedRef.current)) return;
        clearedRef.current = false;
        setDraft(value);
        setEditing(false);
    }, [ownerId, value]);

    // 预览与编辑切换时，React 提交收尾的焦点恢复会把滚动容器写回旧的 scrollTop，正文整体跳动；切换后立即还原切换前的位置。
    const editScrollRef = useRef<{ scroller: HTMLElement; top: number } | null>(null);
    const rememberScroll = (element: HTMLElement | null) => {
        const scroller = element ? closestScroller(element) : null;
        editScrollRef.current = scroller ? { scroller, top: scroller.scrollTop } : null;
    };
    useLayoutEffect(() => {
        const saved = editScrollRef.current;
        if (!saved) return undefined;
        const restore = () => { saved.scroller.scrollTop = saved.top; };
        restore();
        const frame = window.requestAnimationFrame(() => { restore(); editScrollRef.current = null; });
        return () => window.cancelAnimationFrame(frame);
    }, [editing]);

    const blank = useMemo(() => isRichTextBlank(draft), [draft]);
    useLayoutEffect(() => {
        onDraftDirtyChange?.(editing && draft !== value && !(blank && isRichTextBlank(value)));
    }, [editing, draft, value, blank, onDraftDirtyChange]);
    const previewHtml = useMemo(() => sanitizeRichTextHtml(compatibleEditorHtml(draft, { wrapPreviewTables })), [draft, wrapPreviewTables]);
    const previewRef = useRef<HTMLDivElement | null>(null);
    useBrokenImageFallback(previewRef, [previewHtml, editing, blank, readOnly]);

    const { richTextRef, status, save, retry, clear: clearStatus, unsaved } = useOptimisticDescriptionSave({
        ownerId,
        editing,
        // 没改内容（含原本为空、仍为空）直接回到预览，不显示保存状态，也不提示必填。
        isUnchanged: html => (normalize ? normalize(html) : html) === value || (isRichTextBlank(html) && isRichTextBlank(value)),
        validate: (html) => {
            if (readOnly) throw new Error('当前内容不可编辑');
            if (requiredMessage && isRichTextBlank(html)) {
                clearedRef.current = true;
                throw new Error(requiredMessage);
            }
            clearedRef.current = false;
            validate?.(html);
        },
        commit: (html) => {
            setDraft(normalize ? normalize(html) : html);
            rememberScroll(editorRef.current);
            setEditing(false);
        },
        persist: async (html) => {
            const next = normalize ? normalize(html) : html;
            if (next !== value) await persist(next);
        },
    });
    unsavedRef.current = unsaved;

    const startEditing = (element: HTMLElement | null, point?: { x: number; y: number }) => {
        scheduledRef.current = false;
        setFocusAt(point);
        rememberScroll(element);
        onEditStart?.();
        setEditing(true);
    };
    const discard = () => {
        clearedRef.current = false;
        setDraft(value);
        clearStatus();
        setEditing(false);
    };
    const scheduleSave = () => {
        if (scheduledRef.current) return;
        scheduledRef.current = true;
        window.setTimeout(() => { scheduledRef.current = false; void save(); }, 0);
    };
    useImperativeHandle(ref, () => ({
        getValue: () => draft,
        edit: () => {
            if (!readOnly && !editingRef.current) startEditing(previewRef.current);
        },
        save: () => save(),
        isEditing: () => editingRef.current,
    }));

    useEffect(() => {
        if (!editing) return undefined;
        // 编辑器 onBlur 可能被容器内空白点击吞掉；捕获阶段兜底，编辑器与浮层之外的点击/焦点转移都保存退出。
        const closeIfOutside = (target: EventTarget | null) => {
            if ((target instanceof Node && (editorRef.current?.contains(target) || editingActionRef?.current?.contains(target))) || isInsideRichTextOverlay(target)) return;
            scheduleSave();
        };
        const handleMouseDown = (event: MouseEvent) => closeIfOutside(event.target);
        const handleFocusIn = (event: FocusEvent) => {
            if (event.target === document.body || event.target === document.documentElement) return;
            closeIfOutside(event.target);
        };
        document.addEventListener('mousedown', handleMouseDown, true);
        document.addEventListener('focusin', handleFocusIn, true);
        return () => {
            document.removeEventListener('mousedown', handleMouseDown, true);
            document.removeEventListener('focusin', handleFocusIn, true);
        };
    }, [editing, editingActionRef]);

    // 所有提示统一浮在内容区右上角，编辑与预览位置相同。
    // preparing 只是读取编辑器内容（有上传时编辑器自己提示「媒体上传中…」），不显示保存中，避免未修改时闪一下。
    const statusNode = status.kind === 'saving' ? <EditorStatus tone="progress" message="保存中…" />
        : status.kind === 'saved' ? <EditorStatus tone="success" message={savedMessage} />
        : status.kind === 'error' ? <EditorStatus tone="error" message={status.message} actions={status.phase === 'persist' ? [
            { label: '重试', onClick: retry },
            // 业务拒绝（如需求已完成）重试无效，放弃本地草稿回到已保存内容，否则页面一直停在未保存状态。
            { label: '放弃修改', onClick: discard },
        ] : []} />
        : null;

    if (editing) {
        // ProseMirror also prevents the browser default for an unused Escape in its editable root.
        return <div ref={editorRef} className="detail-description-editor" onKeyDown={(event) => {
            if (event.key !== 'Escape' || event.nativeEvent.isComposing || event.keyCode === 229) return;
            if (event.defaultPrevented && !(event.target instanceof Element && event.target.matches('.ProseMirror'))) return;
            event.preventDefault();
            event.stopPropagation();
            if (status.kind !== 'preparing') discard();
        }}>
            <RichTextEditor
                key={ownerId}
                ref={richTextRef}
                disabled={status.kind === 'preparing'}
                status={statusNode}
                value={draft}
                onCharacterCountChange={onCharacterCountChange}
                onChange={(html) => {
                    setDraft(html);
                    if (status.kind === 'error' && status.phase === 'validate') clearStatus();
                    if (!isRichTextBlank(html)) clearedRef.current = false;
                }}
                onBlur={() => {
                    if (!editingActionRef?.current?.contains(document.activeElement)) scheduleSave();
                }}
                // 编辑器异常时放弃草稿，回到已保存的内容。
                onCancel={discard}
                projectId={projectId}
                imageUpload={imageUpload}
                placeholder={placeholder}
                minHeight={minHeight}
                variant="seamless"
                focusAt={focusAt}
                autoFocus
            />
            {renderFooter?.(draft)}
        </div>;
    }

    const preview = (draft === value ? previewContent : undefined) ?? <RichTextHtmlPreview data-slate-editor="true" className={PREVIEW_CLASS} html={previewHtml} renderCodeBlock={renderCodeBlock} />;
    if (readOnly) {
        return <div ref={previewRef}><DetailDescriptionPreview resetKey={ownerId} className="detail-description-preview min-h-8" onClick={(event) => {
            if (previewImageFromEvent(event.target)) { event.preventDefault(); event.stopPropagation(); }
        }}>
            {statusNode ? <div className="crte-preview-status">{statusNode}</div> : null}
            {blank ? <EmptyState variant="compact" label={emptyLabel} /> : preview}
        </DetailDescriptionPreview></div>;
    }
    // 长描述折叠（超出约 360px 显示「展开全部」）；外层 div 供断图占位监听整个预览区。
    return <div ref={previewRef}><DetailDescriptionPreview
        resetKey={ownerId}
        role="button"
        tabIndex={0}
        className="detail-description-preview crte-preview-host min-h-8 cursor-text"
        style={{ minHeight }}
        data-editable="true"
        aria-label={ariaLabel}
        onClick={(event) => {
            const selection = window.getSelection();
            if (selection?.rangeCount && !selection.isCollapsed && selection.getRangeAt(0).intersectsNode(event.currentTarget)) {
                event.preventDefault();
                return;
            }
            if (previewImageFromEvent(event.target)) { event.preventDefault(); event.stopPropagation(); return; }
            const anchor = event.target instanceof Element ? event.target.closest('a') : null;
            if (anchor) {
                const href = anchor.getAttribute('href');
                if (href) window.open(href, '_blank', 'noopener,noreferrer');
                event.preventDefault();
                return;
            }
            startEditing(event.currentTarget, { x: event.clientX, y: event.clientY });
        }}
        onKeyDown={(event) => {
            if (event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' ')) return;
            event.preventDefault();
            startEditing(event.currentTarget);
        }}
    >
        {statusNode ? <div className="crte-preview-status">{statusNode}</div> : null}
        {/* 空白时与编辑器空文档提示同排版，看起来就是可直接输入的输入框。 */}
        {blank ? <div className={PREVIEW_CLASS}><p className="crte-preview-placeholder">{`${placeholder}，${SLASH_HINT}`}</p></div> : preview}
    </DetailDescriptionPreview></div>;
});
