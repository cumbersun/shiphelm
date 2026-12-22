import { DetailDescriptionSection } from '@/views/requirement-lifecycle/DetailDescriptionSection';
import { forwardRef, type ReactNode } from 'react';
import type { PatchBugInput } from '@/api/bugApi';
import type { InlineRichTextFieldHandle } from '@/components/rich-text-editor/InlineRichTextField';

export type BugDescriptionEditorHandle = InlineRichTextFieldHandle;

/** BUG 描述：与需求、任务、项目描述同一编辑器与保存交互（右上角提示保存中/已保存/失败重试）。 */
export const BugDescriptionEditor = forwardRef<BugDescriptionEditorHandle, {
    html: string;
    children?: ReactNode;
    onPatch: (p: PatchBugInput) => Promise<unknown>;
    /** 实体标识；默认按单个 BUG 详情使用。 */
    ownerId?: string;
    projectId?: string | null;
}>(function BugDescriptionEditor({ html, onPatch, ownerId = 'bug-description', projectId, children }, ref) {
    return (
        <DetailDescriptionSection
            dataNodeId="1729:107289"
            editorRef={ref}
            ownerId={ownerId}
            value={html}
            placeholder="请输入 BUG 描述"
            ariaLabel="编辑 BUG 描述"
            projectId={projectId}
            persist={(next) => onPatch({ description: next })}
        >{children}</DetailDescriptionSection>
    );
});
