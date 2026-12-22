/**
 * 动态主输入框的本地草稿。
 *
 * 只覆盖「新评论」这一种形态：楼层回复和编辑既有评论都不存草稿
 * （编辑态的内容真源在服务端，草稿并存就要做版本比对，收益不抵成本）。
 *
 * 草稿按对象隔离：同一需求下的需求级动态和它某个工作项的动态是两条草稿，
 * 同一对象在需求详情 / 工作台 / 发布看板打开时共用一条 —— 草稿属于
 * 「我对这个对象想说的话」，不属于某个页面。
 */

import type { ActivityAttachmentInput, ActivityObjectType } from '@/api/activityApi';
import { buildFormDraftKey, readFormDraft, saveOrClearFormDraft } from '@/utils/formDraft';

/** 草稿里的附件只留元信息：File 不可序列化，storageObjectId 已经在服务端 */
export type ActivityComposerDraftAttachment = Pick<
    ActivityAttachmentInput,
    'storageObjectId' | 'fileName' | 'fileSize' | 'contentType'
>;

export interface ActivityComposerDraft {
    content: string;
    attachments: ActivityComposerDraftAttachment[];
}

export function buildActivityComposerDraftKey(objectType: ActivityObjectType, objectId: string) {
    return buildFormDraftKey('activity-comment', [objectType, objectId]);
}

/**
 * 剔掉正文里指向 blob: 的图片。
 *
 * 编辑器里粘贴的图片在上传完成前是 blob: 地址，刷新后这些地址一律失效，
 * 恢复出来只会是破图。
 */
export function stripBlobImages(content: string) {
    return content
        .split('\n')
        .filter((line) => !/^!\[[^\]]*\]\(blob:/.test(line.trim()))
        .join('\n');
}

export function readActivityComposerDraft(key: string): ActivityComposerDraft | null {
    const draft = readFormDraft<ActivityComposerDraft>(key);
    if (!draft) return null;
    const content = typeof draft.content === 'string' ? draft.content : '';
    const attachments = Array.isArray(draft.attachments) ? draft.attachments : [];
    if (!content.trim() && attachments.length === 0) return null;
    return { content, attachments };
}

/** 空内容不留空草稿，否则下次打开会恢复出一个「有内容」的空输入框（清空按钮会跟着亮） */
export function saveActivityComposerDraft(
    key: string,
    draft: { content: string; attachments: ActivityAttachmentInput[] },
) {
    const content = stripBlobImages(draft.content);
    const attachments: ActivityComposerDraftAttachment[] = draft.attachments.map((item) => ({
        storageObjectId: item.storageObjectId,
        fileName: item.fileName,
        fileSize: item.fileSize,
        contentType: item.contentType,
    }));
    if (!content.trim() && attachments.length === 0) {
        saveOrClearFormDraft(key, null);
        return;
    }
    saveOrClearFormDraft<ActivityComposerDraft>(key, { content, attachments });
}

export function clearActivityComposerDraft(key: string) {
    saveOrClearFormDraft(key, null);
}
