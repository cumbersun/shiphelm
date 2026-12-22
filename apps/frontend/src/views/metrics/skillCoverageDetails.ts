import { createTabularWorkbook } from './qualityReviewExport';

export type CoverageScope = 'all' | 'covered' | 'uncovered';
export interface SkillCoverageDetail {
    workItemId: string;
    taskTitle: string;
    requirementId: string;
    requirementNo: string;
    requirementTitle: string;
    requirementUrl: string;
    nodeCode: string;
    completedAt: string;
    covered: boolean;
    runs: number;
}
export const coverageStageLabel = (stage: string) => ({ solution_design: '需求方案设计', ui_design: 'UI设计', development: '需求开发', testing: '需求测试' }[stage] ?? stage);
export function createSkillCoverageWorkbook(items: SkillCoverageDetail[]) {
    return createTabularWorkbook([
        ['任务 ID', '任务名称', '需求编号', '需求名称', '节点', '覆盖状态', '执行次数', '需求完成时间', '需求链接'],
        ...items.map(item => [item.workItemId, item.taskTitle, item.requirementNo, item.requirementTitle, coverageStageLabel(item.nodeCode), item.covered ? '已覆盖' : '未覆盖', String(item.runs), item.completedAt, item.requirementUrl]),
    ]);
}
