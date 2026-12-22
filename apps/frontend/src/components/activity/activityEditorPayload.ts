import type { Editor } from '@domternal/core';
import { getMarkdown } from '@domternal/extension-markdown';
import type { ActivityAttachmentInput } from '@/api/activityApi';
import { parseActivityMentionHref } from './activityMentionMarkdown';

export type ActivityEditorPayload = {
    content: string;
    contentFormat: 'markdown';
    mentionedUserIds: string[];
    attachments: ActivityAttachmentInput[];
    /** 编辑器内嵌图片，仅用于 @Abee limen 直传；不写入 activity attachments API。 */
    limenMediaAttachments: ActivityAttachmentInput[];
    plainTextLength: number;
    isEmpty: boolean;
    isOverLimit: boolean;
    canSubmit: boolean;
};

type MentionLookup = {
    findMentions?: () => Array<{ id?: string | null }>;
};

/** Reads mention IDs from Domternal mention nodes, never serialized Markdown. */
export function getActivityMentionedUserIds(editor: Editor): string[] {
    const mentionStorage = editor.storage.mention as MentionLookup | undefined;
    const mentionedUserIds = new Set<string>();
    for (const mention of mentionStorage?.findMentions?.() ?? []) {
        const userId = mention.id?.trim();
        if (userId) mentionedUserIds.add(userId);
    }
    return [...mentionedUserIds];
}

export function getActivityEditorPlainTextLength(editor: Editor): number {
    return getActivityContentLength(getActivityEditorMarkdown(editor));
}

export function getActivityContentLength(content: string): number {
    return Array.from(content.trim()).length;
}

export function getActivityEditorMarkdown(editor: Editor): string {
    return getMarkdown(editor).markdown;
}

export function collectActivityAttachmentURLs(editor: Editor): string[] {
    const urls = new Set<string>();
    editor.state.doc.descendants((node) => {
        for (const mark of node.marks) {
            if (mark.type.name !== 'link') continue;
            const href = typeof mark.attrs.href === 'string' ? mark.attrs.href.trim() : '';
            if (href && !parseActivityMentionHref(href)) urls.add(href);
        }
    });
    return [...urls];
}

export function collectActivityMediaURLs(editor: Editor): string[] {
    const urls = new Set<string>();
    editor.state.doc.descendants((node) => {
        if (node.type.name === 'image') {
            const src = typeof node.attrs.src === 'string' ? node.attrs.src.trim() : '';
            if (src) urls.add(src);
        }
    });
    return [...urls];
}

const IMAGE_EXTENSION = /\.(avif|bmp|gif|jpe?g|png|svg|webp)$/i;

export function isActivityImageUpload(file: Pick<File, 'name' | 'type'>, contentType?: string) {
    const mime = (contentType || file.type || '').trim().toLowerCase();
    if (mime.startsWith('image/')) return true;
    return IMAGE_EXTENSION.test(file.name);
}

export function getEditorAttachments(
    editor: Editor,
    uploadedAttachments: ReadonlyMap<string, ActivityAttachmentInput>,
) {
    return collectActivityAttachmentURLs(editor)
        .map((url) => uploadedAttachments.get(url))
        .filter((attachment): attachment is ActivityAttachmentInput => Boolean(attachment));
}

export function getEditorMediaAttachments(
    editor: Editor,
    uploadedAttachments: ReadonlyMap<string, ActivityAttachmentInput>,
) {
    return collectActivityMediaURLs(editor)
        .map((url) => uploadedAttachments.get(url))
        .filter((attachment): attachment is ActivityAttachmentInput => Boolean(attachment));
}


export function createActivityEditorPayload(
    editor: Editor,
    maxCharacters = Number.POSITIVE_INFINITY,
    attachments: ActivityAttachmentInput[] = [],
    hasEmbeddedMedia = false,
): ActivityEditorPayload {
    const content = getActivityEditorMarkdown(editor);
    const plainTextLength = getActivityContentLength(content);
    const isEmpty = plainTextLength === 0 && attachments.length === 0 && !hasEmbeddedMedia;
    const isOverLimit = plainTextLength > maxCharacters;

    return {
        content,
        contentFormat: 'markdown',
        mentionedUserIds: getActivityMentionedUserIds(editor),
        attachments,
        limenMediaAttachments: [],
        plainTextLength,
        isEmpty,
        isOverLimit,
        canSubmit: !isEmpty && !isOverLimit,
    };
}
