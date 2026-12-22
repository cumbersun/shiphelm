/** 评论 @Abee 的纯工具（无网络/Vite 依赖，便于单测）。 */

import { createActivityMentionMarkdown } from './activityMentionMarkdown';

/** 与 activityEditorExtensions.ABEE_MENTION_USER.id 保持一致。 */
export const ABEE_MENTION_USER_ID = 'abee';

export function isAbeeMentioned(mentionedUserIds: string[] | undefined): boolean {
    return (mentionedUserIds ?? []).some((id) => id === ABEE_MENTION_USER_ID);
}

function isAbeeReplyAuthor(author?: { id?: string; name?: string } | null): boolean {
    if (!author) return false;
    const id = author.id?.trim().toLowerCase();
    if (id === ABEE_MENTION_USER_ID) return true;
    return author.name?.trim().toLowerCase() === 'abee';
}

/**
 * 回复 Abee 时无需再打 @Abee：把虚拟 abee id 补进 mentionedUserIds，后续走 limen 路由。
 * 正式提交仍会用 withoutAbeeMentionIds 剔除，不会写入后端用户校验。
 */
export function withImpliedAbeeMention(
    mentionedUserIds: string[] | undefined,
    replyToAuthor?: { id?: string; name?: string } | null,
): string[] {
    const ids = mentionedUserIds ?? [];
    if (isAbeeMentioned(ids) || !isAbeeReplyAuthor(replyToAuthor)) return [...ids];
    return [...ids, ABEE_MENTION_USER_ID];
}

/** 提交动态评论前剔除虚拟 Abee，避免后端用户校验失败。 */
export function withoutAbeeMentionIds(mentionedUserIds: string[] | undefined): string[] {
    return (mentionedUserIds ?? []).filter((id) => id !== ABEE_MENTION_USER_ID);
}

/** 动态区是否存在进行中的 Abee 流式回复（思考中 / 等待确认）。 */
export function isActivityAbeeBusy(
    replies: ReadonlyArray<{ status: string }> | undefined,
): boolean {
    return (replies ?? []).some(
        (reply) => reply.status === 'streaming' || reply.status === 'awaiting_user',
    );
}

/** 发给 Agent 的文本去掉 Abee mention 标记与纯文本 @Abee，保留其余正文。 */
export function textForAbeeAgent(markdown: string): string {
    return markdown
        .replace(/\[@[^\]]*\]\(#activity-mention-abee\)/gi, ' ')
        .replace(/@Abee\b/gi, ' ')
        .replace(/\s{2,}/g, ' ')
        .trim();
}

/**
 * 去掉正文开头的 @Abee / 活动区 Abee mention markdown（可连续出现）。
 * 评论落库会单独写入 mention 节点，发送给 limen 也不需要再带一份前缀。
 */
export function stripLeadingAbeeDisplay(text: string): string {
    let next = text.trim();
    for (;;) {
        const stripped = next
            .replace(/^@Abee\b\s*/i, '')
            .replace(/^\[@[^\]]*\]\(#activity-mention-abee\)\s*/i, '')
            .trim();
        if (stripped === next) return stripped;
        next = stripped;
    }
}

/** @Abee 评论落库正文：去掉全文已有 @Abee，再统一 prepend 一条 mention markdown。 */
export function buildActivityAbeePersistContent(markdown: string): string {
    const body = textForAbeeAgent(markdown);
    const abeeMentionMd = createActivityMentionMarkdown(ABEE_MENTION_USER_ID, 'Abee');
    return body ? `${abeeMentionMd} ${body}`.trim() : abeeMentionMd;
}

/** 切到 Abee 输入框时的草稿：始终以 @Abee 开头，正文接在后面，末尾留空格方便继续输入。 */
export function draftForAbeeComposer(markdown: string): string {
    const body = textForAbeeAgent(markdown);
    return body ? `@Abee ${body}` : '@Abee ';
}

/** Abee 模式要求输入以 @Abee 开头；删掉开头后应退回评论模式。 */
export function startsWithAbeeDisplay(text: string): boolean {
    return /^@Abee\b/i.test(text.trimStart());
}
