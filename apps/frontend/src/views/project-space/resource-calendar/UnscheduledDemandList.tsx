/**
 * @file src/views/project-space/resource-calendar/UnscheduledDemandList.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 人员下拉面板中的未排期需求列表，被 SchedulePersonRow.tsx 引用。
 * @owner totoro-wbe wick-fe
 */
import { Tooltip as GateTooltip } from '@gate/gate-ui';
import { resolveRequirementNodeStatusMeta } from '@/components/advanced-entity/entityListTagModel';
import { Tag } from '@/ui/Tag';
import { EmptyState } from '@/ui/EmptyState';
import { canViewScheduleDemand, type UnscheduledDemandTableRow } from './utils';

interface UnscheduledDemandListProps {
    rows: UnscheduledDemandTableRow[];
    /** 详情抽屉当前打开的需求，在列表中高亮 */
    activeRequirementId?: string;
    onOpenRequirement: (row: UnscheduledDemandTableRow) => void;
}

export function UnscheduledDemandList({ rows, activeRequirementId, onOpenRequirement }: UnscheduledDemandListProps) {
    if (!rows.length) return <EmptyState className="resource-calendar-person-panel-empty" label="暂无未排期" />;
    return <>{rows.map((row) => {
        const meta = resolveRequirementNodeStatusMeta(row.status ?? '', row.statusText);
        const tag = <Tag variant="status" tone={meta.tone} className="resource-calendar-person-panel-tag !text-[12px]">{meta.label}</Tag>;
        if (!canViewScheduleDemand(row)) {
            return (
                <GateTooltip key={row.rowKey} label="您不在需求对应业务线，无法查看需求详情" position="top" withArrow withinPortal zIndex={1500}>
                    <div className="resource-calendar-person-panel-item" aria-disabled="true">
                        <span className="resource-calendar-person-panel-main">
                            <span className="resource-calendar-person-panel-title">******</span>
                        </span>
                        {tag}
                    </div>
                </GateTooltip>
            );
        }
        const active = row.requirementId === activeRequirementId;
        return (
            <button
                key={row.rowKey}
                type="button"
                className="resource-calendar-person-panel-item"
                aria-current={active || undefined}
                title={row.title}
                onClick={() => onOpenRequirement(row)}
            >
                <span className="resource-calendar-person-panel-main">
                    <span className="resource-calendar-person-panel-title">{row.title}</span>
                </span>
                {tag}
            </button>
        );
    })}</>;
}
