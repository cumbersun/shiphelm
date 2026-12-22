/**
 * Milkdown represents an empty paragraph between blocks as a standalone HTML
 * break marker. Strip only that generated block marker before persistence;
 * inline breaks (for example inside a Markdown table cell) must remain intact.
 */
export function normalizeMarkdownEditorOutput(markdown: string): string {
    return markdown.replace(/^[\t ]*<br\s*\/?>[\t ]*$/gim, '');
}
