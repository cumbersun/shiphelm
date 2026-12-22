/**
 * @file src/views/project-space/project-manage/detail/components/ProjectDescriptionAttachments.tsx
 * @module project-space/project-manage/detail
 * @description 项目描述下的文档附件，复用需求详情附件交互。
 * @owner miquel-fe
 */
import {
    PROJECT_ATTACHMENT_ENTITY_TYPE,
    PROJECT_ATTACHMENT_UPLOAD_CATEGORY,
} from '@/api/attachmentApi';
import { RequirementDescriptionAttachments } from '@/views/requirement-lifecycle/RequirementDescriptionAttachments';

export function ProjectDescriptionAttachments({
    projectId,
    readOnly = false,
}: {
    projectId: string;
    readOnly?: boolean;
}) {
    return (
        <RequirementDescriptionAttachments
            entityId={projectId}
            projectId={projectId}
            entityType={PROJECT_ATTACHMENT_ENTITY_TYPE}
            uploadCategory={PROJECT_ATTACHMENT_UPLOAD_CATEGORY}
            readOnly={readOnly}
        />
    );
}
