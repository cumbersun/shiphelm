/**
 * @file src/views/project-space/bugs/BugInlineRichTextField.tsx
 * @module bugs
 * @description 描述与复盘共用富文本编辑；复盘通过草稿回调收集内容，提交前等待图片上传。
 * @owner beckham-be
 */
import { DetailDescriptionPreview } from '@/ui/DetailDescriptionPreview';
import { DescriptionEditHint } from '@/components/DescriptionEditHint';
import { EmptyState } from '@/ui/EmptyState';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState, type MouseEvent } from 'react';
import { RichTextEditor, RICH_TEXT_HTML_CONTENT_CLASS } from '@/components/RichTextEditor';
import { useRichTextDescriptionSave } from '@/components/useRichTextDescriptionSave';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { isInsideRichTextOverlay, sanitizeRichTextHtml } from '@/components/richTextHtml';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { isRichTextOverLimit, richTextCharCountClassName, richTextCharacterCount } from './retrospective/retrospectiveRichTextLimit';

export interface BugInlineRichTextFieldHandle { save: () => Promise<boolean>; }

export const BUG_RICH_TEXT_TOOLBAR_KEYS = [
    'undo', 'redo', 'clearStyle',
    '|',
    'headerSelect', 'color', 'bgColor',
    '|',
    'bold', 'italic', 'underline', 'through',
    '|',
    'numberedList', 'bulletedList',
    '|',
    'blockquote', 'divider', 'codeBlock',
    '|',
    'uploadImage', 'insertLink',
];

/**
 * BUG 详情里「预览 → 点击进富文本编辑 → 点外部保存」的通用字段。
 * 描述区与复盘区的长文本共用这一套：图片粘贴/上传、保存中等待上传完成、失败重试都在这里。
 */
export const BugInlineRichTextField = forwardRef<BugInlineRichTextFieldHandle, {
    html: string;
    /** 同一页面多个富文本字段时用于区分上传/保存归属 */
    ownerId: string;
    ariaLabel: string;
    emptyText: string;
    /** 值不变时不会调用 */
    onSave: (next: string) => Promise<unknown>;
    /** 复盘编辑时同步本页草稿；不触发接口保存。 */
    onDraftChange?: (next: string) => void;
    minHeight?: number;
    /** 预览态右上角是否显示「编辑」提示（描述区有，复盘行没有） */
    showEditHint?: boolean;
    /** 设置后在编辑框右下角显示「当前/上限」。超出则不保存、不退出编辑。 */
    maxCharacters?: number;
    previewClassName?: string;
    emptyClassName?: string;
}>(function BugInlineRichTextField({
    html,
    ownerId,
    ariaLabel,
    emptyText,
    onSave,
    onDraftChange,
    minHeight = 180,
    showEditHint = true,
    maxCharacters,
    previewClassName = 'detail-description-preview min-h-10 min-w-0 cursor-text',
    emptyClassName = 'text-[12px] text-[var(--app-text-muted)]',
}, ref) {
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState(html);
    const editorRef = useRef<HTMLDivElement | null>(null);
    const saveScheduledRef = useRef(false);
    const sanitizedHtml = useMemo(() => sanitizeRichTextHtml(html), [html]);

    const editingRef = useRef(false);
    editingRef.current = editing;
    useEffect(() => {
        if (!editingRef.current) setDraft(html);
    }, [html]);

    const { richTextRef, saving, saveError, save: commit } = useRichTextDescriptionSave({
        ownerId,
        editing,
        onSave: async (next) => {
            setDraft(next);
            if (next !== html) {
                await onSave(next);
            }
        },
        onSaved: () => setEditing(false),
    });
    const overLimit = maxCharacters != null && isRichTextOverLimit(draft, maxCharacters);
    const overLimitRef = useRef(overLimit);
    overLimitRef.current = overLimit;

    const commitIfWithinLimit = (): Promise<boolean> => {
        if (overLimitRef.current) return Promise.resolve(false);
        return commit();
    };
    useImperativeHandle(ref, () => ({ save: commitIfWithinLimit }));

    const scheduleCommit = () => {
        if (overLimitRef.current || saveScheduledRef.current) return;
        saveScheduledRef.current = true;
        window.setTimeout(() => {
            saveScheduledRef.current = false;
            if (overLimitRef.current) return;
            void commit();
        }, 0);
    };

    useEffect(() => {
        if (!editing) return;

        const isInsideEditor = (target: EventTarget | null) => (
            target instanceof Node && Boolean(editorRef.current?.contains(target))
        );

        const saveIfOutside = (target: EventTarget | null) => {
            if (isInsideEditor(target) || isInsideRichTextOverlay(target)) return;
            scheduleCommit();
        };

        const handleMouseDown = (event: globalThis.MouseEvent) => saveIfOutside(event.target);
        const handleFocusIn = (event: FocusEvent) => {
            const target = event.target;
            if (target === document.body || target === document.documentElement) return;
            saveIfOutside(target);
        };

        document.addEventListener('mousedown', handleMouseDown, true);
        document.addEventListener('focusin', handleFocusIn, true);
        return () => {
            document.removeEventListener('mousedown', handleMouseDown, true);
            document.removeEventListener('focusin', handleFocusIn, true);
        };
    }, [draft, editing, html]);

    const handlePreviewClick = (event: MouseEvent<HTMLDivElement>) => {
        const target = event.target;
        if (target instanceof HTMLImageElement) {
            event.preventDefault();
            event.stopPropagation();
            openPreviewModal({
                url: target.currentSrc || target.src,
                fileName: target.alt || undefined,
                kind: 'image',
            });
            return;
        }
        setEditing(true);
    };

    if (!editing) {
        return (
            <DetailDescriptionPreview resetKey={ownerId} foldable={showEditHint}
                role="button"
                tabIndex={0}
                className={previewClassName}
                data-editable="true"
                aria-label={ariaLabel}
                onClick={handlePreviewClick}
                onKeyDown={(event) => {
                    if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        setEditing(true);
                    }
                }}
            >
                {showEditHint ? <DescriptionEditHint /> : null}
                {!isRichTextBlank(sanitizedHtml) ? (
                    <RichTextHtmlPreview
                        className={RICH_TEXT_HTML_CONTENT_CLASS}
                        html={sanitizedHtml}
                    />
                ) : (
                    <EmptyState variant="compact" label={emptyText} className={emptyClassName} />
                )}
            </DetailDescriptionPreview>
        );
    }

    return (
        <div ref={editorRef} className="detail-description-editor flex flex-col gap-2">
            <RichTextEditor
                ref={richTextRef}
                disabled={saving}
                value={draft}
                onChange={(next) => {
                    setDraft(next);
                    onDraftChange?.(next);
                }}
                onBlur={scheduleCommit}
                minHeight={minHeight}
                toolbarKeys={BUG_RICH_TEXT_TOOLBAR_KEYS}
            />
            {maxCharacters != null ? (
                <output
                    aria-live="polite"
                    className={richTextCharCountClassName(overLimit)}
                >
                    {richTextCharacterCount(draft)}/{maxCharacters}
                </output>
            ) : null}
            {saving ? <div role="status" className="text-[13px] text-[var(--app-text-secondary)]">正在保存，图片上传完成后自动退出…</div> : null}
            {saveError ? <div role="alert" className="text-[13px] text-[var(--app-danger)]">{saveError} <button type="button" disabled={saving} onClick={() => void commitIfWithinLimit()}>重新保存</button></div> : null}
        </div>
    );
});
