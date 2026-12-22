import { preservedMarkdownHtml, preservedMarkdownSource, preservedMarkdownType } from './preservedMarkdown';
import TurndownService from 'turndown';
import { gfm } from 'turndown-plugin-gfm';
import { unified } from 'unified';
import remarkParse from 'remark-parse';
import remarkGfm from 'remark-gfm';
import { markdownToEditorHtml } from '@/components/richTextMarkdownPaste';
import { sanitizeRichTextHtml } from '@/components/richTextHtml';

const converter = new TurndownService({ headingStyle: 'atx', codeBlockStyle: 'fenced', bulletListMarker: '-' });
converter.use(gfm);
// Preserve formatting that Markdown cannot represent as safe inline HTML.
converter.addRule('rich-formatting', {
    filter: node => ['SPAN', 'U', 'SUP', 'SUB', 'VIDEO'].includes(node.nodeName) || !!node.getAttribute('style'),
    replacement: (_content, node) => (node as HTMLElement).outerHTML,
});
const parser = unified().use(remarkParse).use(remarkGfm);
interface Node { type: string; depth?: number; checked?: boolean | null; ordered?: boolean; children?: Node[]; position?: { start: { offset: number }; end: { offset: number } } }
export function supportsDocumentRichText(fileName: string, _markdown: string): boolean {
    return /\.(md|markdown)$/i.test(fileName);
}
const needsPreservation = (node: Node): boolean => ['html', 'footnoteDefinition', 'footnoteReference', 'definition', 'imageReference', 'linkReference'].includes(node.type)
    || node.depth === 6 || typeof node.checked === 'boolean' || !!node.children?.some(needsPreservation);
converter.addRule('workflow-source', {
    filter: node => node.getAttribute('data-w-e-type') === preservedMarkdownType,
    replacement: (_content, node) => '\n\n' + preservedMarkdownSource(node as Element) + '\n\n',
});
converter.addRule('workflow-todo', {
    filter: node => node.getAttribute('data-w-e-type') === 'todo',
    replacement: (content, node) => '\n- [' + ((node as Element).querySelector('input')?.hasAttribute('checked') ? 'x' : ' ') + '] ' + content.trim() + '\n',
});
export function documentToEditorHtml(markdown: string): string {
    const frontmatter = markdown.match(/^---\r?\n[\s\S]*?\r?\n(?:---|\.\.\.)(?=\r?\n|$)/)?.[0];
    const body = frontmatter ? markdown.slice(frontmatter.length) : markdown;
    const root = parser.parse(body) as Node;
    const source = (node: Node) => body.slice(node.position!.start.offset, node.position!.end.offset);
    const blocks = (root.children || []).map(node => {
        const simpleTasks = node.type === 'list' && !node.ordered && node.children?.every(item => typeof item.checked === 'boolean' && item.children?.length === 1 && item.children[0].type === 'paragraph' && !item.children[0].children?.some(needsPreservation));
        if (simpleTasks) return node.children!.map(item => {
            const text = source(item).replace(/^\s*[-+*]\s+\[[ xX]\]\s?/, '');
            const html = markdownToEditorHtml(text).replace(/^<p>/, '').replace(/<\/p>$/, '');
            return '<div data-w-e-type="todo"><input type="checkbox" disabled' + (item.checked ? ' checked' : '') + '>' + html + '</div>';
        }).join('');
        return needsPreservation(node) ? preservedMarkdownHtml(source(node)) : markdownToEditorHtml(source(node));
    });
    if (frontmatter) blocks.unshift(preservedMarkdownHtml(frontmatter));
    return sanitizeRichTextHtml(blocks.join('\n'));
}
export function editorHtmlToDocument(html: string): string {
    const doc = new DOMParser().parseFromString(sanitizeRichTextHtml(html), 'text/html');
    // WangEditor emits width:auto on every table; it is not user formatting.
    doc.querySelectorAll('table').forEach(table => {
        if (table.style.width === 'auto') table.style.removeProperty('width');
        if (!table.style.cssText) table.removeAttribute('style');
    });
    return converter.turndown(doc.body.innerHTML);
}
