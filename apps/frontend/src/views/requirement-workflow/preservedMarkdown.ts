/** Opaque blocks keep syntax that the rich editor cannot represent losslessly. */
export const preservedMarkdownType = 'workflow-markdown-source';
export function preservedMarkdownHtml(source: string): string {
    return `<div data-w-e-type="${preservedMarkdownType}">${encodeURIComponent(source)}</div>`;
}
export function preservedMarkdownSource(element: Element): string {
    return decodeURIComponent(element.textContent || '');
}
