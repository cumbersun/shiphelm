/**
 * @file src/views/project-space/project-manage/detail/gantt/projectGanttView.tsx
 * @module project-space/project-manage/detail
 * @description 项目排期甘特图视图组件
 * @owner miquel-fe
 */
import { useCallback, useEffect, useMemo, useState } from 'react';
import { GanttSkeleton } from '@/ui/ContentSkeletons';
import type { Project } from '@/api/requirementApi';
import { useProjectScheduleQuery } from '@/api/requirementApi';
import { EmptyPanel } from '../components/detailUi';
import {
    PROJECT_GANTT_LEFT_WIDTH,
    PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT,
    buildProjectGanttWeeks,
} from './projectGanttModel';
import { ProjectGanttChart } from './components/ProjectGanttChart';

function ProjectScheduleTab({
    project,
    active,
    onOpenRequirement,
}: {
    project: Project;
    active: boolean;
    onOpenRequirement: (requirementId: string, requirementIds: string[]) => void;
}) {
    const { data, isFetching } = useProjectScheduleQuery(project.id, {
        enabled: active && Boolean(project.id),
    });
    const requirements = data?.requirements ?? [];
    const [expandedRequirementIds, setExpandedRequirementIds] = useState<Set<string>>(new Set());
    const requirementIdsKey = requirements.map((requirement) => requirement.id).join('|');
    const firstExpandableRequirementId = requirements.find((requirement) => requirement.nodeSchedules?.length)?.id;

    useEffect(() => {
        setExpandedRequirementIds((prev) => {
            const availableIds = new Set(requirements.map((requirement) => requirement.id));
            const next = new Set(Array.from(prev).filter((id) => availableIds.has(id)));
            if (next.size === 0 && firstExpandableRequirementId) next.add(firstExpandableRequirementId);
            if (next.size === prev.size && Array.from(next).every((id) => prev.has(id))) return prev;
            return next;
        });
    }, [firstExpandableRequirementId, requirementIdsKey, requirements]);

    const weeks = useMemo(() => buildProjectGanttWeeks(requirements), [requirements]);

    const toggleRequirementExpanded = useCallback((requirementId: string) => {
        setExpandedRequirementIds((prev) => {
            const next = new Set(prev);
            if (next.has(requirementId)) next.delete(requirementId);
            else next.add(requirementId);
            return next;
        });
    }, []);

    const handleOpenRequirement = useCallback((requirementId: string) => {
        onOpenRequirement(requirementId, requirements.map((item) => item.id));
    }, [onOpenRequirement, requirements]);

    if (isFetching && !data) {
        return <GanttSkeleton label="正在加载项目排期" leftWidth={PROJECT_GANTT_LEFT_WIDTH} rowHeight={PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT} />;
    }
    if (requirements.length === 0) return <EmptyPanel description="暂无关联需求，无法生成项目排期" />;

    return (
        <div className="h-full" aria-busy={isFetching}>
            <ProjectGanttChart
                requirements={requirements}
                weeks={weeks}
                expandedRequirementIds={expandedRequirementIds}
                onToggleRequirement={toggleRequirementExpanded}
                onOpenRequirement={handleOpenRequirement}
            />
        </div>
    );
}
export { ProjectScheduleTab };
