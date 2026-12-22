import { useRef } from 'react';
import type { InlineRichTextFieldHandle } from '@/components/rich-text-editor/InlineRichTextField';
import type { Requirement } from '@/types/requirementWorkflow';
import { DetailDescriptionSection } from './DetailDescriptionSection';
import { RequirementDescriptionAttachments } from './RequirementDescriptionAttachments';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { isRequirementFrozen } from './requirementLifecycle';

interface RequirementDescriptionPanelV5Props {
    req: Requirement;
    onPatch: (patch: Partial<Requirement> | Record<string, unknown>) => Promise<unknown>;
}

export function RequirementDescriptionPanelV5({
    req,
    onPatch,
}: RequirementDescriptionPanelV5Props) {
    // 与后端一致：已完成、已终止的需求都拒绝修改描述和附件。
    const readOnly = isRequirementFrozen(req);
    const fieldRef = useRef<InlineRichTextFieldHandle>(null);

    // 详情内其他字段开始编辑时，保存并退出描述编辑。
    useRequirementDetailEditReset(() => {
        if (fieldRef.current?.isEditing()) void fieldRef.current.save();
    });

    return <DetailDescriptionSection
        dataNodeId="1221:131238"
        editorRef={fieldRef}
        ownerId={req.id}
        value={req.description ?? ''}
        readOnly={readOnly}
        placeholder="请输入需求描述"
        ariaLabel="编辑需求描述"
        requiredMessage="请输入需求描述"
        projectId={req.projectId}
        onEditStart={notifyRequirementDetailEditStart}
        persist={html => onPatch({ description: html })}
    >
        <RequirementDescriptionAttachments entityId={req.id} projectId={req.projectId} readOnly={readOnly} />
    </DetailDescriptionSection>;
}
