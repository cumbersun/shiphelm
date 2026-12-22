/**
 * Sources: Codrive tasks 68325a41-3b73-4deb-9be9-79ec29f3750a and
 * b176cd08-cc98-44bd-a324-ad52a66d98a9; see
 * docs/specs/FEAT-7A1C-requirement-artifact-link.spec.md.
 * Artifact role/state values accepted by the requirement artifact API.
 */
export const REQUIREMENT_ARTIFACT_TYPES = {
    WORK_ITEM_INPUT: 'WORK_ITEM_INPUT',
    DRAFT: 'DRAFT',
    FINAL: 'FINAL',
} as const;

export type RequirementArtifactType = typeof REQUIREMENT_ARTIFACT_TYPES[keyof typeof REQUIREMENT_ARTIFACT_TYPES];

function normalizeArtifactType(value: unknown): string {
    return typeof value === 'string' ? value.trim().toUpperCase() : '';
}

/** 任务描述区附件（输入物料） */
export function isWorkItemInputArtifact(artifact: { artifact_type?: unknown }): boolean {
    return normalizeArtifactType(artifact.artifact_type) === REQUIREMENT_ARTIFACT_TYPES.WORK_ITEM_INPUT;
}

/** 文档板块产物：历史草稿 / 最终产物（兼容历史无 artifact_type 的记录） */
export function isDocumentSectionArtifact(artifact: { artifact_type?: unknown }): boolean {
    const type = normalizeArtifactType(artifact.artifact_type);
    return type === '' || type === REQUIREMENT_ARTIFACT_TYPES.DRAFT || type === REQUIREMENT_ARTIFACT_TYPES.FINAL;
}

export function isFinalArtifact(artifact: { artifact_type?: unknown }): boolean {
    return normalizeArtifactType(artifact.artifact_type) === REQUIREMENT_ARTIFACT_TYPES.FINAL;
}

export const REQUIREMENT_ARTIFACT_KINDS = {
    FILE: 'FILE',
    LINK: 'LINK',
} as const;

export type RequirementArtifactKind = typeof REQUIREMENT_ARTIFACT_KINDS[keyof typeof REQUIREMENT_ARTIFACT_KINDS];
