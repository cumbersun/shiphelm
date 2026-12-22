import { Tag } from '@/ui/Tag';
import { IconCopy, IconPencil } from '@/ui/icons';
import { showNotification, Tooltip } from '@gate/gate-ui';
import { useCallback, useRef, useState, type ForwardedRef, type ReactNode } from 'react';
import { InlineRichTextField, type InlineRichTextFieldHandle, type InlineRichTextFieldProps } from '@/components/rich-text-editor/InlineRichTextField';
import { prepareHtml } from '@/components/rich-text-editor/html';
import { copyRichText } from '@/utils/clipboard';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { editorHtmlToDocument } from '@/views/requirement-workflow/documentRichText';
import { RequirementDetailV5Section } from './RequirementDetailV5Layout';
import { useDetailCopyFeedback } from './useDetailCopyFeedback';
import { QualityReviewSuccessIcon } from './work-item-execution-v5/QualityReviewFindingIcons';
import { RequirementSectionActionButton, requirementSectionActionButtonClass } from './RequirementSectionActionButton';

export function DetailDescriptionSection({
    ownerId, readOnly, onEditingChange, editorRef, dataNodeId, children, ...field
}: InlineRichTextFieldProps & {
    editorRef?: ForwardedRef<InlineRichTextFieldHandle>;
    dataNodeId?: string;
    children?: ReactNode;
}) {
    const fieldRef = useRef<InlineRichTextFieldHandle | null>(null);
    const attachField = useCallback((handle: InlineRichTextFieldHandle | null) => {
        fieldRef.current = handle;
        if (typeof editorRef === 'function') editorRef(handle);
        else if (editorRef) editorRef.current = handle;
    }, [editorRef]);
    const [collapsed, setCollapsed] = useState(false);
    const [editing, setEditing] = useState(false);
    const [characterCount, setCharacterCount] = useState(0);
    const copyButtonRef = useRef<HTMLButtonElement>(null);
    const { copied, copyWithFeedback } = useDetailCopyFeedback(ownerId);

    const copyDescription = async () => {
        const value = fieldRef.current?.getValue() ?? '';
        if (isRichTextBlank(value)) {
            showNotification({ type: 'information', message: '暂无可复制的描述' });
            return;
        }
        const html = prepareHtml(value);
        const text = /<[a-z][\s\S]*>/i.test(value) ? editorHtmlToDocument(html) : value;
        await copyWithFeedback(() => copyRichText(html, text));
    };

    return (
        <RequirementDetailV5Section
            title="描述"
            dataNodeId={dataNodeId}
            contentGapClassName="gap-2"
            collapsed={collapsed}
            collapseLabel="描述"
            actions={!collapsed && <>
                <Tooltip label="复制描述">
                    <button
                        ref={copyButtonRef}
                        type="button"
                        aria-label="复制描述"
                        aria-live="polite"
                        className={copied ? 'inline-flex h-7 items-center rounded-full border-0 bg-transparent p-0' : `${requirementSectionActionButtonClass()}${editing ? '' : ' requirement-description-action'}`}
                        onMouseDown={event => { if (editing) event.preventDefault(); }}
                        onClick={copyDescription}
                    >
                        {copied ? (
                            <Tag variant="status" tone="success" leadingIcon={<QualityReviewSuccessIcon />}>复制成功</Tag>
                        ) : <IconCopy size={14} aria-hidden />}
                    </button>
                </Tooltip>
                {editing && !readOnly ? (
                    <span className="inline-flex items-center gap-1 whitespace-nowrap text-[12px] text-[var(--color-text-text-secondary)] tabular-nums">
                        <IconPencil size={14} aria-hidden />
                        编辑中 <span aria-hidden>·</span> {characterCount} 字
                    </span>
                ) : !readOnly && (
                    <RequirementSectionActionButton title="编辑描述" className="requirement-description-action" onClick={() => fieldRef.current?.edit()}>
                        <IconPencil size={14} aria-hidden />
                    </RequirementSectionActionButton>
                )}
            </>}
            onToggleCollapse={() => {
                if (!collapsed && fieldRef.current?.isEditing()) void fieldRef.current.save().then((saved) => { if (saved) setCollapsed(true); });
                else setCollapsed((value) => !value);
            }}
        >
            {/* Preserve pending saves and retryable drafts when the section is folded. */}
            <div className="detail-description-collapse" data-collapsed={collapsed} aria-hidden={collapsed || undefined}
                ref={element => element?.toggleAttribute('inert', collapsed)}>
                <div>
                    <div className="flex flex-col gap-3 pt-2">
                        <div className="requirement-description-surface">
                            <InlineRichTextField
                                {...field}
                                wrapPreviewTables
                                ref={attachField}
                                ownerId={ownerId}
                                readOnly={readOnly}
                                editingActionRef={copyButtonRef}
                                onEditingChange={active => { setEditing(active); onEditingChange?.(active); }}
                                onCharacterCountChange={setCharacterCount}
                            />
                        </div>
                        {children}
                    </div>
                </div>
            </div>
        </RequirementDetailV5Section>
    );
}
