import { ListTitleCell } from './ListTitleCell';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';

export function RequirementTitleCell({ title, href, tooltipZIndex }: { title: string; href: string; tooltipZIndex?: number }) {
    return <ListTitleCell title={title} href={href} tooltipZIndex={tooltipZIndex} entityLabel="需求" icon={<RequirementDocumentIcon />} />;
}
