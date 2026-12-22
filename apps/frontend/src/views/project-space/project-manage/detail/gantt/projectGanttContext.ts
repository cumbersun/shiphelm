/**
 * @file src/views/project-space/project-manage/detail/gantt/projectGanttContext.ts
 * @module project-space/project-manage/detail
 * @description 项目甘特图自定义单元格与视图之间的交互上下文
 * @owner miquel-fe
 */
import { createContext, useContext } from 'react';

type ProjectGanttContextValue = {
    expandedRequirementIds: Set<string>;
    onToggleRequirement: (requirementId: string) => void;
    onOpenRequirement: (requirementId: string) => void;
};

const ProjectGanttContext = createContext<ProjectGanttContextValue | null>(null);

function useProjectGanttContext() {
    const value = useContext(ProjectGanttContext);
    if (!value) throw new Error('useProjectGanttContext must be used within ProjectGanttContext');
    return value;
}

export { ProjectGanttContext, useProjectGanttContext };
export type { ProjectGanttContextValue };
