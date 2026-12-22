/**
 * 新建需求表单的初值来源仲裁。
 *
 * 表单有三个可能的初值来源，优先级固定：
 *
 *     复制需求 > 本地草稿 > 默认值
 *
 * 以前这三者散在 8 个 effect 里各写各的，谁的异步数据先回来谁先写，
 * 于是「最近使用的业务线」会顶掉复制带来的值、默认 PD 会让草稿被当成
 * 「用户已经在填」而整份不恢复。改成先解析、后一次性写入，时序就不再影响结果。
 */

export type RequirementFormValues = Record<string, unknown>;

export type RequirementInitialValueSource = 'copy' | 'draft' | 'defaults';

/** 参与仲裁的表单字段。不在这里的字段（如用户输入过程中的临时态）不受管辖。 */
export const REQUIREMENT_CREATE_SEEDED_FIELDS = [
    'title',
    'description',
    'spaceId',
    'priority',
    'project',
    'templateId',
    'regionalInfo',
    'infoReviewSites',
    'initiatingBusinessId',
    'leadBusinessId',
    'collaborationBusinessIds',
    'iterationId',
    'actualProposer',
    'date',
    'participants',
    'watcherIds',
    'relatedRequirementIds',
] as const;

export interface RequirementInitialValueSources {
    /** 复制需求带来的预填值，非复制场景不传。 */
    copy?: RequirementFormValues;
    /** 本地草稿快照，没有可恢复的草稿时不传。 */
    draft?: RequirementFormValues;
    /** 兜底默认值：静态默认 + 空间/模板首项 + 最近使用 + 当前用户。 */
    defaults: RequirementFormValues;
}

export interface RequirementInitialValueResolution {
    values: RequirementFormValues;
    /** 每个字段最终采用了哪个来源，供测试与排查使用。 */
    sourceByField: Record<string, RequirementInitialValueSource>;
}

/**
 * 逐字段取第一个「提供了这个键」的来源。
 *
 * 判据是 `key in source` 而不是值真假 —— 草稿里的 `participants.PD: []`
 * 表示用户主动把自己删掉了，是一个有效选择，不能因为它是空数组就落回默认值。
 */
export function resolveRequirementCreateInitialValues(
    sources: RequirementInitialValueSources,
): RequirementInitialValueResolution {
    const ordered: Array<[RequirementInitialValueSource, RequirementFormValues | undefined]> = [
        ['copy', sources.copy],
        ['draft', sources.draft],
        ['defaults', sources.defaults],
    ];

    const values: RequirementFormValues = {};
    const sourceByField: Record<string, RequirementInitialValueSource> = {};

    for (const field of REQUIREMENT_CREATE_SEEDED_FIELDS) {
        for (const [name, source] of ordered) {
            if (!source || !(field in source)) continue;
            values[field] = source[field];
            sourceByField[field] = name;
            break;
        }
    }

    return { values, sourceByField };
}
