import { coveragePercent, type SkillCoverageCounts } from './metricsSkillCoverage';
import { buildStageWaitingRows, type StageWaitingMetric } from './metricsStageWaiting';

const roleStages = [
    { role: 'PD', nodeCode: 'solution_design' },
    { role: 'UI', nodeCode: 'ui_design' },
    { role: '研发', nodeCode: 'development' },
    { role: 'QC', nodeCode: 'testing' },
];
export function buildCoverageRoles(metrics: (SkillCoverageCounts & { nodeCode: string })[], stages: StageWaitingMetric[]) {
    const waits = buildStageWaitingRows(stages);
    const rows = roleStages.map(role => {
        const counts = metrics.find(item => item.nodeCode === role.nodeCode);
        const stage = waits.find(item => item.nodeCode === role.nodeCode);
        const totalTasks = counts?.totalTasks ?? 0;
        const coveredTasks = counts?.coveredTasks ?? 0;
        const coverage = totalTasks ? coveredTasks / totalTasks : null;
        return { ...role, totalTasks, coveredTasks, coverage,
            waitingDays: stage?.waitingDays ?? null,
            status: coverage == null ? '暂无任务' : coverage >= .4 ? '渗透达标' : '待加强' };
    });
    return rows.map(row => ({ ...row, waitingRank: row.waitingDays == null ? null :
        1 + rows.filter(other => other.waitingDays != null && other.waitingDays > row.waitingDays!).length }));
}
export function buildCoverageStructure(counts: SkillCoverageCounts) {
    return [
        { label: '交付型任务总数', value: counts.totalTasks, reading: '覆盖率分母 · 个任务' },
        { label: '使用了 Skill / Agent 的交付型任务', value: counts.coveredTasks, reading: '覆盖率分子 · 任务去重' },
        { label: 'Skill / Agent 执行总次数', value: counts.runs, reading: '执行成功率分母 · 次' },
        { label: '执行成功且有有效 FINAL 终稿', value: counts.successfulRuns, reading: '成功且采纳的近似值 · 次' },
        { label: '进行中的执行', value: counts.inProgressRuns ?? 0, reading: '已开始、尚未结束 · 次' },
        { label: '其他已结束执行', value: counts.runs - counts.successfulRuns - (counts.inProgressRuns ?? 0), reading: '失败／中断／成功但无有效 FINAL · 次' },
        { label: '未使用 Skill / Agent 的交付型任务', value: counts.totalTasks - counts.coveredTasks, reading: '覆盖缺口 · 含执行后无有效回写' },
    ];
}
export function buildCoverageActions(counts: SkillCoverageCounts, roles: ReturnType<typeof buildCoverageRoles>) {
    const rows = [{
        finding: `成功且有 FINAL ${counts.successfulRuns} / 执行 ${counts.runs}，成功率 ${coveragePercent(counts.successfulRuns, counts.runs)}`,
        action: counts.runs ? '检查失败、中断及成功但无终稿的执行记录，核对权限与产物回写' : '从四类节点任务发起执行，完成有效产物回写',
        review: '执行成功率 ≥80%（采纳采用 FINAL 近似）',
        status: !counts.runs ? '暂无执行' : counts.successfulRuns / counts.runs >= .8 ? '达标' : '未达标',
    }];
    const lowRoles = roles.filter(role => role.coverage != null && role.coverage < .4)
        .sort((a, b) => (b.waitingDays ?? -1) - (a.waitingDays ?? -1));
    for (const role of lowRoles) {
        rows.push({
            finding: `${role.role} 渗透 ${(role.coverage! * 100).toFixed(1)}%，${role.waitingDays == null ? '暂无有效等待样本' : `阶段平均等待 ${role.waitingDays.toFixed(2)} 天`}`,
            action: role.nodeCode === 'testing' ? '将用例生成与回归辅助接入测试节点任务' : `优先补齐 ${role.role} 节点任务的 Skill / Agent 触发与产物回写`,
            review: `${role.role} 渗透提升；观察对应阶段等待变化`,
            status: '待跟进',
        });
    }
    const gap = counts.totalTasks - counts.coveredTasks;
    rows.push({ finding: `未覆盖交付型任务 ${gap} / ${counts.totalTasks}`,
        action: gap ? '按四类节点排查未执行及执行后无有效回写的任务，逐批补齐' : '持续检查新增任务的执行及回写情况',
        review: '整体覆盖 ≥40%，未覆盖任务数下降',
        status: !counts.totalTasks ? '暂无任务' : gap ? '存在缺口' : '已全覆盖' });
    return rows;
}
