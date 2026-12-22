export const SKILL_CATEGORY_OPTIONS = [
    '产品',
    '开发',
    '测试',
    '项目管理',
    '设计',
    '数据',
    '其他',
] as const;

export type SkillCategory = typeof SKILL_CATEGORY_OPTIONS[number];

export const DEFAULT_SKILL_CATEGORY: SkillCategory = '其他';

interface LegacySkillCategorySource {
    category?: string | null;
    skillKey?: string | null;
    name?: string | null;
    displayName?: string | null;
    description?: string | null;
}

const legacyCategoryMap: Record<string, SkillCategory> = {
    文档: '产品',
    竞品分析: '产品',
    需求设计: '产品',
    UI设计: '设计',
    技术方案设计: '开发',
    安全: '测试',
    安全测试: '测试',
};

export function normalizeSkillCategory(value?: string | null): SkillCategory {
    const normalized = value?.trim();
    return SKILL_CATEGORY_OPTIONS.find((item) => item === normalized) ?? DEFAULT_SKILL_CATEGORY;
}

// 兼容历史 SkillHub 数据：旧数据的 category 没有限制在当前枚举内，后续历史数据清理完成后可删除。
export function normalizeLegacySkillCategory(skill: LegacySkillCategorySource): SkillCategory {
    const rawCategory = skill.category?.trim();
    const knownCategory = SKILL_CATEGORY_OPTIONS.find((item) => item === rawCategory);
    if (knownCategory) return knownCategory;
    if (rawCategory && legacyCategoryMap[rawCategory]) return legacyCategoryMap[rawCategory];
    return DEFAULT_SKILL_CATEGORY;
}

export const SKILL_CATEGORY_SELECT_OPTIONS = SKILL_CATEGORY_OPTIONS.map((category) => ({
    value: category,
    label: category,
}));
