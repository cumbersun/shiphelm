/**
 * @file src/views/project-space/queryViewProjectEnumColumn.ts
 * @module project-space
 * @description 视图页里哪些项目列要走项目管理页同款的枚举中文映射。
 *              抽出来是为了让判定可以单测，并且在 QueryViewDetailPage 的列 kind 判定里
 *              排在「状态列」之前——`health_status` 以 `_status` 结尾，不先拦会被当成状态渲染。
 * @owner wick-fe
 */
import type { EntityKind } from '@/components/advanced-entity/advancedEntityTypes';
import type { ProjectEnumItem } from '@/api/projectEnumApi';

// 与查询引擎 project_type CASE 表达式保持一致：视图按标准类型筛选，展示也使用标准类型名。
const PROJECT_TYPE_ALIASES: Record<string, string> = {
    BUSINESS: 'construction', '业务立项项目': 'construction',
    TECH: 'evolution', '技术立项项目': 'evolution',
    ITERATION: 'iteration', '常规迭代需求': 'iteration',
    IMPROVEMENT: 'improvement', '改善型': 'improvement',
    GOVERNANCE: 'governance', '治理型': 'governance',
};
const PROJECT_TYPE_LABELS: Record<string, string> = {
    construction: '0-1建设型', evolution: '阶段演进型', improvement: '业务改善型',
    governance: '基础治理型', iteration: '常规迭代项目',
};

export function displayQueryViewProjectType(value: string, items?: ProjectEnumItem[]): string {
    const raw = value.trim();
    const key = PROJECT_TYPE_ALIASES[raw] ?? raw;
    return items?.find(item => item.key === key)?.cnValue || PROJECT_TYPE_LABELS[key] || raw || '—';
}

export type QueryViewProjectEnumField = 'healthStatus' | 'projectType' | 'projectLevel' | 'projectBenefit';

const PROJECT_ENUM_FIELD_BY_KEY: Record<string, QueryViewProjectEnumField> = {
    health_status: 'healthStatus',
    healthstatus: 'healthStatus',
    project_type: 'projectType',
    projecttype: 'projectType',
    project_level: 'projectLevel',
    projectlevel: 'projectLevel',
    benefit_achievement: 'projectBenefit',
    benefitachievement: 'projectBenefit',
};

/** 只对 projects 实体生效；其它实体即便有同名字段也不碰。 */
export function resolveQueryViewProjectEnumField(
    entity: EntityKind | undefined,
    columnKey: string,
): QueryViewProjectEnumField | null {
    if (entity !== 'projects') return null;
    const key = columnKey.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`).replace(/^_/, '').toLowerCase();
    return PROJECT_ENUM_FIELD_BY_KEY[key] ?? PROJECT_ENUM_FIELD_BY_KEY[key.replace(/_/g, '')] ?? null;
}
