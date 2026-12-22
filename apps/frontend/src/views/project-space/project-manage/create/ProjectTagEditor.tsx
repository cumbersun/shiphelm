import { useMemo } from 'react';
import { useVisibleTagsQuery } from '@/api/tagApi';
import { WorkItemTagField } from '@/components/work-item-tags/WorkItemTagField';
import { findTagByName } from '@/components/work-item-tags/workItemTagModel';
import type { WorkItemTag } from '@/types/tag';

/** Reuse requirement tag interactions, while the caller owns project persistence or create drafts. */
export function ProjectTagEditor({ spaceId, value, onChange, readOnly = false, onDraftSaveStateChange, pickerDisabled = false }: {
    spaceId: string;
    value: string[];
    onChange: (value: string[]) => void | Promise<void>;
    commitOnClose?: boolean;
    flush?: boolean;
    readOnly?: boolean;
    onDraftSaveStateChange?: (state: { saving: boolean; error: boolean }) => void;
    pickerDisabled?: boolean;
}) {
    const candidates = useVisibleTagsQuery(spaceId);
    const tags = useMemo(() => value.map(name => findTagByName(candidates.data ?? [], name) ?? {
        id: `draft:${name.toLocaleLowerCase()}`, name, kind: 'CUSTOM', createdAt: 0, updatedAt: 0,
    } satisfies WorkItemTag), [value, candidates.data]);
    return <div className="project-tag-editor w-full min-w-0">
        <WorkItemTagField entity="project" id="" spaceId={spaceId} tags={tags} compact
            readOnly={readOnly} disabled={pickerDisabled} onSaveNames={onChange}
            onDraftSaveStateChange={onDraftSaveStateChange} />
    </div>;
}
