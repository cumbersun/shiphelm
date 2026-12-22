import { AcceptanceRequirementLink, acceptanceSourceURL } from './AcceptanceRequirementLink';
import { DetailDescriptionSection } from '@/views/requirement-lifecycle/DetailDescriptionSection';
import type { ReactNode } from 'react';

/** Same editor lifecycle as requirement descriptions, without requirement data dependencies. */
export function TaskDescriptionPanel({ id, value, disabled, onSave, onEditingChange, imageUpload, children, sourceRequirement }: {
    id: string; value: string; disabled: boolean; onSave: (html: string) => Promise<void>;
    onEditingChange: (editing: boolean) => void; imageUpload?: (file: File) => Promise<{ url: string }>;
    children?: ReactNode;
    sourceRequirement?: { id: string; taskTitle: string };
}) {
    const sourceURL = sourceRequirement ? acceptanceSourceURL(value, sourceRequirement.id) : null;
    return <DetailDescriptionSection
        ownerId={id} value={value} readOnly={disabled} placeholder="请输入描述" ariaLabel="编辑任务描述"
        onEditingChange={onEditingChange} imageUpload={imageUpload} persist={onSave}
        previewContent={sourceURL && sourceRequirement
            ? <AcceptanceRequirementLink requirementId={sourceRequirement.id} href={sourceURL} taskTitle={sourceRequirement.taskTitle} />
            : undefined}
    >{children}</DetailDescriptionSection>;
}
