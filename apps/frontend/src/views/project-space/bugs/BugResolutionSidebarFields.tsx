import type { BugEnumItem } from '@/api/bugApi';
import { BUG_RESOLUTION_REASON_LABEL, type BugDetail } from '@/types/bug';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { SidebarFieldLabel } from '../detail-sidebar';
import { lookupEnumLabel } from './bugSidebarShared';
import { isRetrospectiveVisible } from './retrospective/retrospectiveModel';

export function BugResolutionSidebarFields({ bug, resolveResults }: {
    bug: Pick<BugDetail, 'discoveryPhase' | 'resolution' | 'note'>;
    resolveResults?: BugEnumItem[];
}) {
    if (!bug.discoveryPhase || isRetrospectiveVisible(bug)) return null;

    const reason = bug.resolution?.reason;
    const fields = [
        { label: '解决结果', value: reason && lookupEnumLabel(resolveResults, reason, BUG_RESOLUTION_REASON_LABEL) },
        { label: '缺陷根因', value: bug.note?.trim() },
    ];

    return (
        <dl className="m-0 flex min-w-0 flex-col">
            {fields.map(({ label, value }) => (
                <div key={label} className="flex min-h-[28px] min-w-0 items-baseline py-1">
                    <dt className="flex shrink-0"><SidebarFieldLabel label={label} /></dt>
                    <dd className="property-value-weight m-0 min-w-0 flex-1 whitespace-pre-wrap px-2 text-[12px] leading-4 text-[var(--detail-property-text)] [overflow-wrap:anywhere]">
                        {value || <PropertyEmptyValue label="—" />}
                    </dd>
                </div>
            ))}
        </dl>
    );
}
