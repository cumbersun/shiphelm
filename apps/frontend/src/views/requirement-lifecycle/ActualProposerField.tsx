import type { ComponentProps } from 'react';
import { RequirementUserPlaceholderIcon } from './RequirementUserPlaceholderIcon';
import { SidebarInlineTextField } from './SidebarInlineTextField';

export function ActualProposerField(props: Omit<ComponentProps<typeof SidebarInlineTextField>, 'field' | 'placeholder' | 'leading'>) {
    return <SidebarInlineTextField {...props} field="实际提出人" placeholder="需求实际提出人" leading={<RequirementUserPlaceholderIcon size={16} />} />;
}
