import type { CaseCatalogType } from '@/api/testCase';

export type CaseImportTargetMode = 'existing' | 'new';

export interface CaseImportTargetInput {
    targetMode: CaseImportTargetMode;
    targetSetId: string;
    newSetName: string;
    newSetBusinessId: string;
    catalogType: CaseCatalogType;
    newSetRequirementId?: string;
}

export type CaseImportTargetField = 'targetSetId' | 'newSetName' | 'newSetBusinessId' | 'newSetRequirement';

/**
 * 导入目标逐字段校验（与新建集合同口径）：返回各字段提示文案的 i18n 键，空对象表示通过。
 * 错误逐字段显示在控件下方，多个字段同时缺失时一次全报出来。
 * 新建集合缺业务线时单独提示「请选择业务线」，不再混用「请选择目标集合或填写新集合名称」。
 */
export function getCaseImportTargetErrors(input: CaseImportTargetInput): Partial<Record<CaseImportTargetField, string>> {
    if (input.targetMode === 'existing') {
        return input.targetSetId ? {} : { targetSetId: 'caseManagement.import.targetRequired' };
    }
    const errors: Partial<Record<CaseImportTargetField, string>> = {};
    if (!input.newSetName.trim()) errors.newSetName = 'caseManagement.import.targetRequired';
    if (!input.newSetBusinessId) errors.newSetBusinessId = 'caseManagement.create.businessRequired';
    if (input.catalogType === 'REQUIREMENT' && !input.newSetRequirementId) errors.newSetRequirement = 'caseManagement.create.requirementRequired';
    return errors;
}
