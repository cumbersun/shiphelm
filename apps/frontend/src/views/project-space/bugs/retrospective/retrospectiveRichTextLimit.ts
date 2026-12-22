/** 复盘富文本上限：按可见文字计，不含标签。 */
export const BUG_RETROSPECTIVE_RICH_TEXT_MAX_CHARACTERS = 2000;

/** 与 BugInlineRichTextField 右下角字数一致 */
export function richTextCharCountClassName(overLimit: boolean): string {
    return [
        'pointer-events-none self-end text-right text-[12px] font-normal leading-[18px]',
        overLimit ? 'text-[var(--function-error,var(--app-danger))]' : 'text-[var(--color-text-text-tertiary,#a0a3a7)]',
    ].join(' ');
}

/** 复盘富文本的可见字数。空编辑器（如 `<p><br></p>`）计为 0。 */
export function richTextCharacterCount(html: string): number {
    const text = html
        .replace(/<[^>]*>/g, '')
        .replace(/&nbsp;/gi, ' ')
        .replace(/&amp;/gi, '&')
        .replace(/&lt;/gi, '<')
        .replace(/&gt;/gi, '>')
        .replace(/&quot;/gi, '"')
        .replace(/&#39;|&apos;/gi, "'")
        .replace(/\u00a0/g, ' ')
        .trim();
    return Array.from(text).length;
}

export function isRichTextOverLimit(html: string, maxCharacters: number): boolean {
    return richTextCharacterCount(html) > maxCharacters;
}
