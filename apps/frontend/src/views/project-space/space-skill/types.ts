import type { SkillVisibility } from '@/api/spaceSkillApi';
import type { SkillDropUploadMode } from './skillUploadDrop';

export type { SkillVisibility } from '@/api/spaceSkillApi';

export type BatchSkillEditStatus = 'editing' | 'pending' | 'completed';

/** 列表行（由 Lark 18.2 skills[] 映射） */
export interface SpaceSkillRow {
    skillId: string;
    name: string;
    description: string;
    /** 展示用：卡片系列或 nodeCode */
    scenarioTag: string;
    visibility: SkillVisibility;
    canEdit: boolean;
    usageSteps: string[];
    audienceAndScenarios: string;
    cardIds: string[];
}

export interface SpaceSkillCardGroup {
    id: string;
    title: string;
    roleLabel: string;
    skills: SpaceSkillRow[];
}

export interface SpaceSkillCardOption {
    id: string;
    label: string;
    children?: SpaceSkillCardOption[];
}

/** 选择文件夹后的本地项；「下一步」上传后带 resourceUrl */
export interface ParsedUploadItem {
    id: string;
    folderName: string;
    files: File[];
    resourceUrl?: string;
    storageObjectId?: string;
    storageResourceUrl?: string;
    rootDir?: string;
    skillDir?: string;
    skillPath?: string;
    uploadMode?: SkillDropUploadMode;
    sourceZipFile?: File;
    parsedSkillKey?: string;
    parsedName?: string;
    parsedDescription?: string;
    /** 仅在创建/更新向导内存中保留，用于服务端 AI 分析，不进入列表和详情响应。 */
    skillContent?: string;
}

export interface SkillFormValues {
    skillKey?: string;
    name: string;
    /** Lark：templateNodeIds；表单仍用 cardIds 存 uuid */
    cardIds: string[];
    description: string;
    audienceAndScenarios: string;
    usageSteps: string[];
    visibility: SkillVisibility;
}
