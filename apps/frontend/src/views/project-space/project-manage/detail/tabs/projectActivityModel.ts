/**
 * @file src/views/project-space/project-manage/detail/tabs/projectActivityModel.ts
 * @module project-space/project-manage/detail
 * @description 项目动态发布模式、占位文案与 Activity 创建请求映射。
 * @owner miquel-fe
 */
import type { ActivityAttachmentInput, CreateActivityCommentInput, CreateActivityTopicInput } from '@/api/activityApi';

export type ProjectActivityMode = 'comment' | 'progress';

export const PROJECT_PROGRESS_TEMPLATE = [
    '核心进度：',
    '当前风险：',
    '需要升级协调的事项：',
].join('  \n');

export function getProjectActivityComposerValue(mode: ProjectActivityMode): string | undefined {
    return mode === 'progress' ? PROJECT_PROGRESS_TEMPLATE : undefined;
}

export function buildProjectActivityCreateInput(
    mode: ProjectActivityMode,
    projectId: string,
    payload: {
        content: string;
        contentFormat: 'markdown';
        mentionedUserIds: string[];
        attachments: ActivityAttachmentInput[];
        riskType?: string;
    },
): CreateActivityCommentInput | CreateActivityTopicInput {
    const input: CreateActivityCommentInput = {
        objectType: 'project',
        objectId: projectId,
        content: payload.content,
        contentFormat: payload.contentFormat,
        mentionedUserIds: payload.mentionedUserIds,
        attachments: payload.attachments,
    };
    return mode === 'progress' ? {
        ...input,
        title: '项目进展',
        subType: 'progress',
        riskType: payload.riskType,
    } : input;
}
