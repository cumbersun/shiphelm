const mentionHrefPrefix = '#activity-mention-';

function encodeMentionUserId(userId: string) {
    return encodeURIComponent(userId).replace(/[!'()*]/g, (character) => (
        `%${character.charCodeAt(0).toString(16).toUpperCase()}`
    ));
}

export function escapeActivityMentionMarkdownText(text: string) {
    return text.replace(/[\\\[\]]/g, '\\$&');
}

/** A safe Markdown fragment used to persist a structured activity mention. */
export function createActivityMentionMarkdown(userId: string, username: string) {
    return `[@${escapeActivityMentionMarkdownText(username)}](${createActivityMentionHref(userId)})`;
}

/** A fragment URL keeps the mention inert if a generic Markdown renderer is used. */
export function createActivityMentionHref(userId: string) {
    return `${mentionHrefPrefix}${encodeMentionUserId(userId)}`;
}

/** Returns an ID only for the reserved activity-mention Markdown link syntax. */
export function parseActivityMentionHref(href?: string) {
    if (!href?.startsWith(mentionHrefPrefix)) return undefined;
    try {
        const userId = decodeURIComponent(href.slice(mentionHrefPrefix.length)).trim();
        return userId || undefined;
    } catch {
        return undefined;
    }
}
