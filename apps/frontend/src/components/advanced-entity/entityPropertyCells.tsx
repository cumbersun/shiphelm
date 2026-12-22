import { Popover } from 'antd';
import type { ReactNode } from 'react';
import type { BugStatus, BugSeverity } from '@/types/bug';
import { EntityPropertyValue } from './EntityPropertyValue';
import { BUG_STATUS_LABELS, BUG_SEVERITY_CODE } from './entityListTagModel';
import { BugStatusIcon, BugSeverityIcon, BugClientTypeIcon } from '@/views/project-space/bugs/bugSidebarShared';
import { ProjectStatusIcon } from '@/views/project-space/project-manage/create/projectCreateOptions';
import { getProjectDetailStatusMeta } from '@/views/project-space/project-manage/detail/ProjectDetailDrawerModel';

export function renderBugStatusValue(status: string, displayLabel?: string): ReactNode {
    const label = displayLabel && displayLabel !== '-' ? displayLabel : BUG_STATUS_LABELS[status as BugStatus]?.label ?? status;
    return <EntityPropertyValue icon={<BugStatusIcon status={status as BugStatus} />} empty={!label}>{label}</EntityPropertyValue>;
}

export function renderBugSeverityValue(severity: string, displayLabel?: string): ReactNode {
    const label = displayLabel && displayLabel !== '-' ? displayLabel : severity;
    return <EntityPropertyValue icon={severity in BUG_SEVERITY_CODE ? <BugSeverityIcon severity={severity as BugSeverity} /> : undefined} empty={!label}>{label}</EntityPropertyValue>;
}

export function renderProjectStatusValue(status: string): ReactNode {
    const meta = getProjectDetailStatusMeta(status);
    return <EntityPropertyValue icon={<ProjectStatusIcon status={status} />}>{meta.label}</EntityPropertyValue>;
}


/** Keep the existing two-value preview and click-to-expand behavior for long multi-values. */
export function renderBugClientTypeValue(types: string[], labels: string[], fieldLabel = '所属端'): ReactNode {
    if (!types.length) return <EntityPropertyValue empty />;
    const values = types.map((type, index) => labels[index] || type);
    return <span className="inline-flex max-w-full min-w-0 items-center gap-1">
        <EntityPropertyValue icon={<BugClientTypeIcon />}>{values.slice(0, 2).join('、')}</EntityPropertyValue>
        {values.length > 2 && <Popover trigger="click" placement="bottomLeft" arrow={false}
            content={<div className="flex flex-col gap-2 text-[12px]">{values.map((label, index) => <span key={types[index]}>{label}</span>)}</div>}>
            <button type="button" className="applied-filter-more" aria-label={`查看全部 ${values.length} 个${fieldLabel}`} onClick={event => event.stopPropagation()}>+{values.length - 2}</button>
        </Popover>}
    </span>;
}
