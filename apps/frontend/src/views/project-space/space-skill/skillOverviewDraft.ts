import type { SkillOverview, SkillOverviewCard } from '@/api/spaceSkillApi';

export const DEFAULT_SUITABLE_SCENARIOS = ['目标明确的开发任务', '已提供完成任务所需的基础材料', '需要统一输出结构和质量标准', '结果需要由员工复核确认'];
export const DEFAULT_UNSUITABLE_SCENARIOS = ['关键目标尚未确定', '缺少必要材料或访问权限', '需要专业人员承担最终责任', '超出当前能力声明的边界'];
export const DEFAULT_REQUIRED_INPUTS = ['明确的任务目标', '完成工作所需的材料', '期望格式与验收要求'];
export const DEFAULT_EXPECTED_OUTPUTS = ['与目标对应的结构化产出', '使用的材料和判断依据', '限制、异常和潜在问题', '需要员工补充或决策的内容'];

export function generateSkillOverviewDraft(name: string, description: string): SkillOverview {
    const trimmedName = name.trim() || '该 Skill';
    return {
        oneLineOverview: description.trim() || `${trimmedName} 会根据任务目标和已提供材料执行标准流程，并输出可复核的结构化结果。`,
        capabilities: [],
        outcomes: [],
        suitableScenarios: [...DEFAULT_SUITABLE_SCENARIOS],
        unsuitableScenarios: [...DEFAULT_UNSUITABLE_SCENARIOS],
        requiredInputs: [...DEFAULT_REQUIRED_INPUTS],
        expectedOutputs: [...DEFAULT_EXPECTED_OUTPUTS],
    };
}

export function skillOverviewToTextarea(values: string[]) {
    return values.join('\n');
}

export interface SkillOverviewFormValues {
    oneLineOverview: string;
    capabilities: SkillOverviewCard[];
    outcomes: SkillOverviewCard[];
    suitableScenarios: string;
    unsuitableScenarios: string;
    requiredInputs: string;
    expectedOutputs: string;
}

export function buildParsedSkillOverviewForm(description: string): SkillOverviewFormValues {
    return {
        oneLineOverview: description.trim(),
        capabilities: [],
        outcomes: [],
        suitableScenarios: '',
        unsuitableScenarios: '',
        requiredInputs: '',
        expectedOutputs: '',
    };
}

export function buildAISuggestedOverviewForm(currentOneLineOverview: string, suggestion: SkillOverview): SkillOverviewFormValues {
    return {
        oneLineOverview: currentOneLineOverview.trim() || suggestion.oneLineOverview.trim(),
        capabilities: suggestion.capabilities ?? [],
        outcomes: suggestion.outcomes ?? [],
        suitableScenarios: skillOverviewToTextarea(suggestion.suitableScenarios),
        unsuitableScenarios: skillOverviewToTextarea(suggestion.unsuitableScenarios),
        requiredInputs: skillOverviewToTextarea(suggestion.requiredInputs),
        expectedOutputs: skillOverviewToTextarea(suggestion.expectedOutputs),
    };
}
